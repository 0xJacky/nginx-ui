# Server

`app.ini` 的 `[server]` 分区用于设置 Nginx UI 服务器的地址、协议和各项限制。

**偏好设置** > **服务器** 会显示这些设置，您可以在那里修改 HTTPS、HTTP/2、HTTP/3 和证书。其他选项请在 `app.ini` 中或通过[环境变量](./env#server)设置，然后重启 Nginx UI。

## Host
- 类型：`string`
- 版本：`>= v2.0.0-beta.37`
- 默认值：空，表示监听所有网络接口
- 示例：`127.0.0.1`

Nginx UI 监听的地址。如果只允许同一台机器上的反向代理访问 Nginx UI，请设为 `127.0.0.1`。

## Port
- 类型：`uint`
- 版本：`>= v2.0.0-beta.37`
- 默认值：`9000`

Nginx UI 监听的端口。如果端口已被其他服务占用，请修改此选项。

## Unix 域套接字 {#unix-domain-socket}

如需只监听 Unix 域套接字而不监听 TCP，请在 **`[listener]` 分区**中设置 `UnixSocket`。该选项自 v2.7.0 起可用。

```ini
[listener]
UnixSocket = /run/nginx-ui/nginx-ui.sock
```

对应的环境变量为 `NGINX_UI_LISTENER_UNIX_SOCKET`。

- 留空（默认）时，继续使用 `[server]` 分区的 `Host` 和 `Port`。
- 设置其他值时会替换 TCP 监听。该值必须是绝对路径，且只能包含字母、数字和 `/ . _ - + @ ~`，因为 Nginx UI 会把它写入生成的 Nginx 配置。
- Windows 不支持 Unix 套接字，`EnableH3` 需要 UDP，也不能与它同时使用。配置了套接字时，设置页面会拒绝启用 HTTP/3。
- `EnableHTTPS` 对套接字同样有效。此时内置的 Nginx UI 模板和维护配置会使用 `https://unix:`。

### SocketMode

- 类型：`string`
- 默认值：`0666`

套接字的八进制权限（环境变量 `NGINX_UI_LISTENER_SOCKET_MODE`）。客户端需要写权限才能连接，而反向代理通常以其他用户（例如 `nginx`）运行，因此默认允许所有用户连接。如需限制访问，请设置更严格的权限，例如 `0660`，并限制上级目录的属主和权限。

启动 Nginx UI 之前请先创建上级目录。使用 systemd 时，可以由 `RuntimeDirectory=nginx-ui` 管理。启动时，Nginx UI 会删除异常退出后残留的套接字文件；如果套接字仍在使用中，或该路径是普通文件，Nginx UI 将无法启动。

平滑重启期间套接字保持打开。如需修改套接字路径，或在 TCP 与套接字之间切换，请完全停止 Nginx UI 后再启动：平滑重启后它会继续使用原来的监听方式，并记录一条警告日志。

反向代理的 location 可以这样写：

```nginx
location / {
    proxy_pass http://unix:/run/nginx-ui/nginx-ui.sock:;
}
```

请求头和 WebSocket 的配置请参考 [Nginx 代理示例](./nginx-proxy-example)。Nginx UI 信任所有连接到该套接字的进程所转发的客户端 IP 请求头，因此只应允许可信的本地进程访问，并让反向代理覆盖这些请求头。没有携带转发请求头的客户端视为 `127.0.0.1`。

## RunMode

- 类型：`string`
- 支持的值：`release`、`debug`
- 默认值：`release`（v3.2.0 及更早版本为 `debug`）

运行模式决定 Nginx UI 记录多少日志，以及遇到意外错误时返回什么内容。升级不会改变 `app.ini` 中已有的值。

| 模式 | 日志 | 遇到意外错误时的响应 |
|---|---|---|
| `release` | `Info` 及以上级别 | `Server Error`，详细信息见日志 |
| `debug` | 所有级别，以及每条 SQL 及其执行时间和调用者 | 错误原文 |

日志级别按严重程度递增依次为 `Debug`、`Info`、`Warn`、`Error`、`Panic` 和 `Fatal`。

## EnableHTTPS

- 类型：`bool`
- 默认值：`false`

启用后，Nginx UI 在其端口上提供 HTTPS，不再提供 HTTP。此选项需要同时设置 `SSLCert` 和 `SSLKey`。在 **偏好设置** 中修改后，Nginx UI 会重启。

如果 Nginx UI 前面的反向代理已经终止 TLS，则不需要启用此选项。

## SSLCert

- 类型：`string`
- 示例：`/etc/nginx/ssl/nginx-ui.example.com/fullchain.cer`

`EnableHTTPS` 所用证书文件的路径。您可以在 **偏好设置** > **服务器** 中选择一个已管理的证书。设置页面只接受 Nginx 配置目录中的文件。

## SSLKey

- 类型：`string`
- 示例：`/etc/nginx/ssl/nginx-ui.example.com/private.key`

与 `SSLCert` 对应的私钥文件路径。

## EnableH2

- 类型：`bool`
- 默认值：`false`

此选项用于启用 HTTP/2，需要先启用 `EnableHTTPS`：未启用 HTTPS 时，设置页面会拒绝启用 HTTP/2，在 `app.ini` 中设置也不会生效。

## EnableH3

- 类型：`bool`
- 默认值：`false`

此选项用于启用 HTTP/3，与 `EnableH2` 一样需要先启用 `EnableHTTPS`。

HTTP/3 监听与 `Port` 相同编号的 UDP 端口。端口不可用时，Nginx UI 会记录一条错误日志，并在没有 HTTP/3 的情况下继续提供其他协议。平滑重启后也是如此，直到下一次完全停止再启动。

## PayloadMaxBytes

- 类型：`int`
- 默认值：`0`，即 10 MiB
- 版本：`>= v2.6.0`

Nginx UI 接受的最大请求体，单位为字节。负数表示不限制。上传插件包使用单独的限制。

## DisablePayloadTrim

- 类型：`bool`
- 默认值：`false`
- 版本：`>= v3.1.0`

Nginx UI 会删除提交文本首尾的空格和不可见字符。启用此选项可关闭该行为。

## ShutdownTimeoutSeconds

- 类型：`int`
- 默认值：`0`，即 15 秒
- 版本：`>= v2.6.0`

Nginx UI 停止时等待进行中请求完成的时间，单位为秒。

## TrustedProxies

- 类型：`[]string`
- 默认值：空
- 版本：`>= v3.3.0`

反向代理的地址和网段。Nginx UI 会将此列表与 [`[auth]` 分区的 `TrustedProxies`](./config-auth#trustedproxies) 合并，因此只需设置其中一个，建议使用 `[auth]` 中的选项。

## ReadHeaderTimeoutSeconds

- 类型：`int`
- 默认值：`10`
- 版本：`>= v3.3.0`

客户端发完请求头的时限，单位为秒。负数表示不限制。

## IdleTimeoutSeconds

- 类型：`int`
- 默认值：`120`
- 版本：`>= v3.3.0`

没有进行中请求的连接的保留时间，单位为秒。不影响 WebSocket 连接和耗时较长的响应。Nginx UI 前面的反向代理应当更早关闭空闲连接。负数表示不限制。

## ReadTimeoutSeconds

- 类型：`int`
- 默认值：`0`，表示不限制
- 版本：`>= v3.3.0`

客户端发完整个请求的时限，单位为秒。设置后也会中断较慢的上传。

## WriteTimeoutSeconds

- 类型：`int`
- 默认值：`0`，表示不限制
- 版本：`>= v3.3.0`

Nginx UI 响应请求的时限，单位为秒。设置后也会中断下载和其他耗时较长的响应，例如助手的回答。

## 已废弃的配置项 {#deprecated-keys}

在 v2.0.0-beta.36 及更早版本中，以下配置项属于 `[server]` 分区。使用更新的版本首次启动时，如果 `app.ini` 的该分区中有 `JwtSecret`，Nginx UI 会把这些值迁移到新的配置项。新的配置请直接使用新配置项。

### HttpHost

- 类型：`string`
- 替代选项：[`Host`](#host)

### HttpPort

- 类型：`int`
- 替代选项：[`Port`](#port)

### JwtSecret

- 类型：`string`
- 替代选项：[`App.JwtSecret`](./config-app#jwtsecret)

### NodeSecret

- 类型：`string`
- 替代选项：[`Node.Secret`](./config-node#secret)

### HTTPChallengePort

- 类型：`int`
- 替代选项：[`Cert.HTTPChallengePort`](./config-cert#httpchallengeport)

### Email

- 类型：`string`
- 替代选项：[`Cert.Email`](./config-cert#email)

### Database

- 类型：`string`
- 替代选项：[`Database.Name`](./config-database#name)

### StartCmd

- 类型：`string`
- 替代选项：[`Terminal.StartCmd`](./config-terminal#startcmd)

### PageSize

- 类型：`int`
- 替代选项：[`App.PageSize`](./config-app#pagesize)

### CADir

- 类型：`string`
- 替代选项：[`Cert.CADir`](./config-cert#cadir)

### GithubProxy

- 类型：`string`
- 替代选项：[`Http.GithubProxy`](./config-http#githubproxy)

### CertRenewalInterval

- 类型：`int`
- 替代选项：[`Cert.RenewalInterval`](./config-cert#certrenewalinterval)

### RecursiveNameservers

- 类型：`[]string`
- 替代选项：[`Cert.RecursiveNameservers`](./config-cert#recursivenameservers)

### SkipInstallation

- 类型：`bool`
- 替代选项：[`Node.SkipInstallation`](./config-node#skipinstallation)

### Name

- 类型：`string`
- 替代选项：[`Node.Name`](./config-node#name)

### InsecureSkipVerify

- 类型：`bool`
- 替代选项：[`Http.InsecureSkipVerify`](./config-http#insecureskipverify)
