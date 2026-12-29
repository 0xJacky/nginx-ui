# 在 Kubernetes 上安装

官方 Helm Chart 部署内置 Nginx 的 Nginx UI 容器。它是一个普通应用，不是 Kubernetes Ingress Controller。

```mermaid
flowchart TB
  accTitle: Chart 部署的内容
  accDescr: 请求经过可选的 Ingress 和 Service 到达唯一的 Pod。Pod 中的 Nginx 在 80 端口接收请求，再转发到 9000 端口的 Nginx UI。两个 PVC 分别保存 /etc/nginx 和 /etc/nginx-ui。
  B["浏览器"] --> I["Ingress<br/>可选"] --> S["Service<br/>:80"] --> N
  subgraph P["Pod"]
    N["Nginx<br/>:80"] --> U["Nginx UI<br/>:9000"]:::ui
  end
  N --- V1[("PVC<br/>/etc/nginx")]
  U --- V2[("PVC<br/>/etc/nginx-ui")]
```

## 系统要求 {#requirements}

- Kubernetes 1.25 或更高版本
- Helm 3
- 默认 StorageClass，或已有的 PersistentVolumeClaim
- 默认配置需要至少 2 GiB 持久化存储

Nginx UI 只能有一个实例写入数据。Chart 固定使用一个副本，并采用 `Recreate` 部署策略，避免两个 Pod 同时写入同一份配置或 SQLite 数据库。

## 从自托管仓库安装 {#install-from-the-self-hosted-repository}

```shell
helm repo add nginx-ui https://cloud.nginxui.com/helm
helm repo update nginx-ui
helm install nginx-ui nginx-ui/nginx-ui \
  --namespace nginx-ui \
  --create-namespace \
  --set 'extraEnv[0].name=NGINX_UI_IGNORE_DOCKER_SOCKET' \
  --set-string 'extraEnv[0].value=true'
```

等待 Deployment 和两个 PersistentVolumeClaim 就绪：

```shell
kubectl get deployment,pod,pvc -n nginx-ui
kubectl rollout status deployment/nginx-ui -n nginx-ui
```

如需从本地访问，请转发 HTTP Service 端口：

```shell
kubectl port-forward -n nginx-ui service/nginx-ui 8080:80
```

打开 `http://127.0.0.1:8080`。请在 Pod 启动后 10 分钟内，从 Nginx UI 数据卷读取一次性安装密钥：

```shell
kubectl exec -n nginx-ui deployment/nginx-ui -- \
  cat /etc/nginx-ui/.install_secret
```

## Ingress

Chart 可以创建标准的 Kubernetes Ingress，将请求转发到内置 Nginx 的 HTTP 端口：

```yaml
ingress:
  enabled: true
  className: nginx
  hosts:
    - host: nginx-ui.example.com
      paths:
        - path: /
          pathType: Prefix
  tls:
    - secretName: nginx-ui-tls
      hosts:
        - nginx-ui.example.com
```

将以上内容保存为 `values.yaml`，并在安装时加上 `--values values.yaml`。集群中必须已经存在 Ingress Controller 和 TLS Secret。

## 持久化 {#persistence}

Chart 默认创建并保留以下 PVC：

| PVC | 容器路径 | 用途 |
| --- | --- | --- |
| `nginx` | `/etc/nginx` | 内置 Nginx 的配置 |
| `nginxUI` | `/etc/nginx-ui` | 数据库、应用设置、安装密钥、日志索引和已安装的插件 |

可选的 `www` PVC 挂载到 `/var/www`。可通过 `persistence.<name>.storageClass` 为每个 PVC 指定 StorageClass，或通过 `persistence.<name>.existingClaim` 使用已有的 PVC。

Chart 创建的 PVC 默认带有 `helm.sh/resource-policy: keep`，因此卸载 release 后配置和数据库仍会保留。手动删除这些 PVC 之前，请先备份其中的内容。

## 环境变量 {#environment-variables}

通过 `extraEnv` 向 Nginx UI 传递[环境变量](./env)：

```yaml
extraEnv:
  - name: NGINX_UI_IGNORE_DOCKER_SOCKET
    value: "true"
```

Pod 中没有 Docker Socket，此变量用于关闭依赖它的功能。如果不设置，缺少 Socket 会导致系统检查失败，安装向导无法继续。

## 升级 {#upgrade}

```shell
helm repo update nginx-ui
helm upgrade nginx-ui nginx-ui/nginx-ui \
  --namespace nginx-ui \
  --reuse-values
```

升级时会先停止旧 Pod 再启动新 Pod，因此 Nginx 会短暂不可用。

## 相关内容 {#related}

- [完成安装向导](./getting-started#finish-the-install-wizard)
- [升级 Nginx UI](./upgrade)
- [备份与恢复](./backup-restore)
