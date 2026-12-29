# Http

## GithubProxy

- 类型：`string`
- 版本：`>= v2.0.0-beta.37`
- 默认值：空，此时使用 `https://cloud.nginxui.com/`

此选项用于设置 Nginx UI 下载自身发行版和插件包时加在 GitHub URL 前面的地址。如果您有自己的 GitHub 镜像，可以在这里设置。

## HTTPProxy

- 类型：`string`
- 版本：`>= v2.6.0`
- 默认值：空
- 示例：`http://proxy.example.com:8080`

此选项用于设置 Nginx UI 对外请求所用的 HTTP 代理，包括检查新版本、下载 GeoLite2 数据库、OIDC 登录、Microsoft Teams 通知以及插件。助手使用单独的设置，参见 [Proxy](./config-openai#proxy)。

您可以在 **偏好设置** > **HTTP** 中设置 `GithubProxy` 和 `HTTPProxy`。

## InsecureSkipVerify

- 版本：`>= v2.0.0-beta.37`
- 类型：`bool`
- 默认值：`false`

启用此选项后，Nginx UI 向其他服务器（例如节点和被监控的站点）发送请求时不再验证 TLS 证书。

::: warning 警告
不验证证书时，网络路径上的第三方可以读取和篡改这些请求。条件允许时，请改为在主机上安装这些服务器的 CA 证书。
:::

## WebSocketTrustedOrigins

- 类型：`[]string`
- 版本：`>= v2.3.4`
- 默认值：空
- 示例：`http://localhost:5173,https://admin.example.com`

此选项用于列出额外允许建立 WebSocket 连接的浏览器来源。

当浏览器的 `Origin` 请求头与请求地址一致时，Nginx UI 接受 WebSocket 连接。请求地址取自 `Host`、`X-Forwarded-Host` 和 `X-Forwarded-Proto` 请求头。如果反向代理像 [Nginx 代理示例](./nginx-proxy-example)那样转发了这些请求头，则无需在这里添加。

当代理无法转发公开访问地址，或开发时前端与后端运行在不同端口时，请添加相应的来源。每一项由协议、主机名和端口（非默认端口时）组成。请尽量保持列表最小。

来源检查是两层保护之一。每个连接还需要一个短期令牌，该令牌只有与签发时所用浏览器的 Cookie 一起使用才有效。
