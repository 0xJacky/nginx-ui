# Nginx 反向代理示例

本示例将运行在 `http://127.0.0.1:9000/` 上的 Nginx UI 通过 HTTPS 发布到一个域名上，HTTP 请求会被重定向。

```mermaid
flowchart LR
  accTitle: Nginx 位于 Nginx UI 之前
  accDescr: 浏览器通过 HTTPS 访问 Nginx 的 443 端口，Nginx 把请求转发到同一台服务器上 127.0.0.1:9000 的 Nginx UI。
  B["浏览器"] -->|"HTTPS :443"| N
  subgraph S["服务器"]
    N["Nginx"] -->|"HTTP 127.0.0.1:9000"| U["Nginx UI"]:::ui
  end
```

如果 Nginx UI 不是运行在官方 Docker 镜像中，请把反向代理的地址添加到 `app.ini` 并重启 Nginx UI：

```ini
[auth]
TrustedProxies = 127.0.0.1
```

没有此设置时，Nginx UI 会忽略转发的客户端地址，所有访客在登录限制和 `IPWhiteList` 中都视为 `127.0.0.1`。请只填写您能控制的代理地址。

如果只能通过该代理访问 Nginx UI，建议同时将 [`Host`](./config-server#host) 设为 `127.0.0.1`。

请替换 `<your_server_name>` 以及证书和私钥的路径：

```nginx
server {
    listen          80;
    listen          [::]:80;

    server_name     <your_server_name>;
    return 301 https://$host$request_uri;
}

map $http_upgrade $connection_upgrade {
    default upgrade;
    ''      close;
}

server {
    listen  443       ssl;
    listen  [::]:443  ssl;
    http2   on;

    server_name         <your_server_name>;

    ssl_certificate     /path/to/ssl_cert;
    ssl_certificate_key /path/to/ssl_cert_key;

    location / {
        proxy_set_header    Host                $host;
        proxy_set_header    X-Real-IP           $remote_addr;
        proxy_set_header    X-Forwarded-For     $proxy_add_x_forwarded_for;
        proxy_set_header    X-Forwarded-Proto   $scheme;
        proxy_set_header    X-Forwarded-Host    $http_host;
        proxy_http_version  1.1;
        proxy_set_header    Upgrade             $http_upgrade;
        proxy_set_header    Connection          $connection_upgrade;
        proxy_pass          http://127.0.0.1:9000/;
    }
}
```

第一个 `server` 块将 HTTP 重定向到 HTTPS。第二个 `server` 块提供 HTTPS，并把请求转发到端口 `9000`。

以下请求头对 Nginx UI 很重要：

| 请求头 | 用途 |
|---|---|
| `X-Real-IP`、`X-Forwarded-For` | 访客的地址 |
| `Host`、`X-Forwarded-Host`、`X-Forwarded-Proto` | 公开访问地址。Nginx UI 会将其与 WebSocket 连接的来源比较 |
| `Upgrade`、`Connection` | WebSocket 连接。仅当浏览器请求升级时，`map` 块才会将 `Connection` 设为 `upgrade` |

如需检查结果，请打开 **系统** > **自我检查**，其中 **WebSocket** 一项应为绿色。

## 限制对 Nginx UI 的访问 {#restrict-access-to-nginx-ui}

如果不想让陌生人看到登录页，请使用下面的方法，而不是设置一个隐藏路径。路径会留在浏览器历史、日志和书签里，
Nginx UI 也没有提供这样的设置。

- **只允许自己的网络访问。** 在 [`IPWhiteList`](./config-auth.md#ipwhitelist) 中填写 IP 地址或 CIDR 网段，
  或者给 Nginx UI 所在的站点应用[访问列表](./access-lists)，由 Nginx 直接拒绝其他客户端。
- **通过 VPN 访问**，不对外发布这个站点。
- **要求客户端证书**，适合没有固定地址的用户。没有您的 CA 所签证书的浏览器只会看到 Nginx 的错误页：

```nginx
server {
    # ...
    ssl_client_certificate /etc/nginx/ssl/admin-ca.crt;
    ssl_verify_client      on;
}
```

::: warning 注意
不要在 Nginx UI 前面加 HTTP Basic 认证。两者都使用 `Authorization` 请求头：Nginx UI 用它发送会话，
Nginx 会把它当成错误的 Basic 密码并返回 `401`。
:::

## 访问日志 {#access-log}

浏览器无法为 WebSocket 连接设置请求头，因此部分发往 `/api/` 的请求会在查询字符串中携带凭据。默认的 `combined` 格式会把查询字符串写入访问日志。建议为 Nginx UI 站点使用不含查询字符串的日志格式：

```nginx
# 与 server 块同级
log_format nginx_ui '$remote_addr - $remote_user [$time_local] '
                    '"$request_method $uri $server_protocol" '
                    '$status $body_bytes_sent "-" "$http_user_agent"';

# 在 Nginx UI 的 server 块中
access_log /var/log/nginx/nginx-ui.access.log nginx_ui;
```

`$uri` 是不含查询字符串的路径。Referer 也可能包含查询字符串，因此不记录。如果不需要 Nginx UI 的访问日志，可以改用 `access_log off;`。

站点编辑器中内置的“Nginx UI”模板会自动添加这样的日志格式，使用唯一的名称，并写入 Nginx 的默认访问日志。如果复制该站点，请在副本中重命名日志格式。

已有的访问日志如果包含查询字符串，请按机密数据处理，包括其备份以及发送到其他系统的副本。请求失败时，错误日志仍可能记录完整的请求行。

### 官方 Docker 镜像 {#official-docker-image}

从 v3.3.1 起，官方 Docker 镜像中的 `conf.d/nginx-ui.conf` 以同样的方式不再把查询字符串写入访问日志。日志仍写入 `/var/log/nginx/access.log`。

如果您在更早的版本中挂载了 `/etc/nginx`，则以您目录中的文件为准：

- 如果它是 v1.4.2 或更高版本自带且未修改过的 `conf.d/nginx-ui.conf`，使用新镜像启动容器时会替换该文件，旧文件以 `.bak.<时间>` 为扩展名保留在同一目录。设置了 `NGINX_UI_PRESERVE_BUNDLED_CONF=true` 时不会替换。
- 如果修改过该文件，它会保持不变。除非您已自行设置该站点的访问日志，否则它会继续记录查询字符串。

要确认是否已更新，请在 `conf.d/nginx-ui.conf` 中查找 `nginx_ui_docker`。如果没有，且 server 块中没有自己的 `access_log`，请自行添加日志格式，然后测试并重载 Nginx：

```nginx
# 在 server 块上方
log_format nginx_ui_docker '$remote_addr - $remote_user [$time_local] '
                           '"$request_method $uri $server_protocol" '
                           '$status $body_bytes_sent "-" '
                           '"$http_user_agent" "$http_x_forwarded_for"';

# 在 server 块中
access_log /var/log/nginx/access.log nginx_ui_docker;
```

新文件会为该站点单独设置日志。如果您的 `nginx.conf` 关闭了访问日志、将其写入其他位置或使用了其他格式，请在 server 块中设置，并使用不含查询字符串的格式。此后该文件视为已修改，不会再被替换。如果复制该文件用于其他站点，请在副本中重命名日志格式，因为 Nginx 不允许两个同名的格式。

## 路径前缀后的配对节点 {#paired-nodes-behind-a-path-prefix}

如果节点发布在 `/nui/` 下，请在主控节点上将其 URL 设为 `https://node.example.com/nui`。请使用 `location /nui/`，并在 `proxy_pass http://127.0.0.1:9000/` 末尾保留斜杠，这样后端收到的是 `/api/...`，而不是 `/nui/api/...`。

配对节点之间的 HTTP 请求和 WebSocket 握手会对去掉节点 URL 前缀后的后端路径签名，发出的 URL 仍包含该前缀。其余路径、查询字符串、请求方法和请求体都受签名保护，转发请求头不影响签名的路径。如果代理进一步改写其余路径或查询字符串，签名将失效。
