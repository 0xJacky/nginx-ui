# 在 Kubernetes 上安裝

官方 Helm Chart 部署內建 Nginx 的 Nginx UI 容器。它是一個一般應用程式，不是 Kubernetes Ingress Controller。

```mermaid
flowchart TB
  accTitle: Chart 部署的內容
  accDescr: 請求經過可選的 Ingress 和 Service 到達唯一的 Pod。Pod 中的 Nginx 在 80 連接埠接收請求，再轉送到 9000 連接埠的 Nginx UI。兩個 PVC 分別儲存 /etc/nginx 和 /etc/nginx-ui。
  B["瀏覽器"] --> I["Ingress<br/>可選"] --> S["Service<br/>:80"] --> N
  subgraph P["Pod"]
    N["Nginx<br/>:80"] --> U["Nginx UI<br/>:9000"]:::ui
  end
  N --- V1[("PVC<br/>/etc/nginx")]
  U --- V2[("PVC<br/>/etc/nginx-ui")]
```

## 系統需求 {#requirements}

- Kubernetes 1.25 或更高版本
- Helm 3
- 預設 StorageClass，或既有的 PersistentVolumeClaim
- 預設設定需要至少 2 GiB 持久化儲存空間

Nginx UI 只能有一個實例寫入資料。Chart 固定使用一個副本，並採用 `Recreate` 部署策略，避免兩個 Pod 同時寫入同一份設定或 SQLite 資料庫。

## 從自架儲存庫安裝 {#install-from-the-self-hosted-repository}

```shell
helm repo add nginx-ui https://cloud.nginxui.com/helm
helm repo update nginx-ui
helm install nginx-ui nginx-ui/nginx-ui \
  --namespace nginx-ui \
  --create-namespace \
  --set 'extraEnv[0].name=NGINX_UI_IGNORE_DOCKER_SOCKET' \
  --set-string 'extraEnv[0].value=true'
```

等待 Deployment 和兩個 PersistentVolumeClaim 就緒：

```shell
kubectl get deployment,pod,pvc -n nginx-ui
kubectl rollout status deployment/nginx-ui -n nginx-ui
```

如需從本機存取，請轉發 HTTP Service 連接埠：

```shell
kubectl port-forward -n nginx-ui service/nginx-ui 8080:80
```

開啟 `http://127.0.0.1:8080`。請在 Pod 啟動後 10 分鐘內，從 Nginx UI 資料磁碟區讀取一次性安裝密鑰：

```shell
kubectl exec -n nginx-ui deployment/nginx-ui -- \
  cat /etc/nginx-ui/.install_secret
```

## Ingress

Chart 可以建立標準的 Kubernetes Ingress，將請求轉發到內建 Nginx 的 HTTP 連接埠：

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

將以上內容儲存為 `values.yaml`，並在安裝時加上 `--values values.yaml`。叢集中必須已經存在 Ingress Controller 和 TLS Secret。

## 持久化 {#persistence}

Chart 預設建立並保留以下 PVC：

| PVC | 容器路徑 | 用途 |
| --- | --- | --- |
| `nginx` | `/etc/nginx` | 內建 Nginx 的設定 |
| `nginxUI` | `/etc/nginx-ui` | 資料庫、應用程式設定、安裝密鑰、日誌索引和已安裝的外掛 |

選用的 `www` PVC 掛載到 `/var/www`。可透過 `persistence.<name>.storageClass` 為每個 PVC 指定 StorageClass，或透過 `persistence.<name>.existingClaim` 使用既有的 PVC。

Chart 建立的 PVC 預設帶有 `helm.sh/resource-policy: keep`，因此解除安裝 release 後設定和資料庫仍會保留。手動刪除這些 PVC 之前，請先備份其中的內容。

## 環境變數 {#environment-variables}

透過 `extraEnv` 向 Nginx UI 傳遞[環境變數](./env)：

```yaml
extraEnv:
  - name: NGINX_UI_IGNORE_DOCKER_SOCKET
    value: "true"
```

Pod 中沒有 Docker Socket，此變數用於關閉依賴它的功能。如果不設定，缺少 Socket 會導致系統檢查失敗，安裝精靈無法繼續。

## 升級 {#upgrade}

```shell
helm repo update nginx-ui
helm upgrade nginx-ui nginx-ui/nginx-ui \
  --namespace nginx-ui \
  --reuse-values
```

升級時會先停止舊 Pod 再啟動新 Pod，因此 Nginx 會短暫無法使用。

## 相關內容 {#related}

- [完成安裝精靈](./getting-started#finish-the-install-wizard)
- [升級 Nginx UI](./upgrade)
- [備份與還原](./backup-restore)
