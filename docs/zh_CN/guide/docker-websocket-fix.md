# 持久化 Docker 部署的 WebSocket 修复

::: tip 适用范围
使用官方 Docker 镜像，`/etc/nginx` 保存在由旧版本 Nginx UI 创建的卷上，并且容器前面还有另一层反向代理（宿主机 Nginx、Cloudflare、Traefik 等）终止 TLS。
:::

## 症状 {#symptoms}

终端、实时日志等 WebSocket 连接失败，但网页界面的其他部分正常。

原因是容器内的 Nginx 把 `X-Forwarded-Proto` 替换为自己的 `$scheme`（`http`）。Nginx UI 用 `https://` 的来源与 `http://` 的地址比较，因此拒绝连接。

## 自动修复（推荐） {#automatic-fix-recommended}

1. 打开 **系统** > **自我检查**。
2. 找到 **捆绑的 nginx-ui.conf 包含 WebSocket 反向代理修复**。
3. 点击 **尝试修复**。Nginx UI 会把原文件保存为同目录下的 `nginx-ui.conf.bak.<时间>`，修改文件，测试配置并重载 Nginx。

::: warning 修复失败时
Nginx UI 会从备份恢复原文件，错误信息中包含备份的路径。请使用下面的手动修复。
:::

更新容器时，未修改过的旧版本文件会被自动替换，因此自我检查只会发现您修改过的文件。

## 手动修复 {#manual-fix}

编辑容器中的 `/etc/nginx/conf.d/nginx-ui.conf`：

::: code-group

```nginx [conf.d/nginx-ui.conf 顶部新增]
map $http_x_forwarded_proto $forwarded_proto {
    default $http_x_forwarded_proto;
    ''      $scheme;
}
map $http_x_forwarded_host $forwarded_host {
    default $http_x_forwarded_host;
    ''      $http_host;
}
```

```diff [location / 内部替换]
-        proxy_set_header   X-Forwarded-Proto    $scheme;
-        proxy_set_header   X-Forwarded-Host     $http_host;
+        proxy_set_header   X-Forwarded-Proto    $forwarded_proto;
+        proxy_set_header   X-Forwarded-Host     $forwarded_host;
```

:::

如果 `location /` 块中没有 `X-Forwarded-Host` 这一行，请直接添加新的一行。

然后测试并重载 Nginx：

```bash
docker exec <container> nginx -t
docker exec <container> nginx -s reload
```

## 禁用自动升级 {#opt-out}

::: info
在容器上设置 `NGINX_UI_PRESERVE_BUNDLED_CONF=true` 可以关闭启动时的自动替换。自我检查中的修复功能仍然可用。
:::

如果您删除了 `/etc/nginx/conf.d/nginx-ui.conf`，它不会再被创建。只有 `/etc/nginx` 为空时，容器才会复制内置的文件。

如果完全不需要 Nginx UI 运行内置的 Nginx，请设置 `NGINX_UI_DISABLE_BUNDLED_NGINX=true`。此时容器不会初始化 `/etc/nginx`，内置 Nginx 保持空闲，自我检查也不再包含此检查项。
