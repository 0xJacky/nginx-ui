# 故障排查

请先运行[自我检查](#self-check)，它能发现最常见的问题，并可以修复其中一部分。如果全部为绿色，请查看与您的问题对应的章节。

## 自我检查 {#self-check}

打开 **系统** > **自我检查**。打开网页界面时 Nginx UI 也会自动运行检查，如果有项目失败，会在顶部显示红色横幅。

- 绿色：该项正常。
- 黄色：Nginx UI 可以使用，但建议查看该项。
- 红色：某项功能无法工作。在安装向导中，红色项目会阻止安装。

Nginx UI 能够修复的项目旁会显示 **尝试修复**。该操作需要管理员权限，如果您绑定了第二因素，还需要验证。修复 `nginx.conf` 之前，会在同一目录保存一份副本 `nginx.conf.bak.<数字>`。手动修复后，请点击 **重新检查**。

### 目录与 nginx.conf {#directories-and-nginx-conf}

| 项目 | 含义 | 修复方法 |
|---|---|---|
| **网站目录存在** | Nginx 配置目录中缺少 `sites-available` 或 `sites-enabled` | **尝试修复** 会创建它们 |
| **Nginx.conf 包含 sites-enabled 目录** | `nginx.conf` 的 `http` 块没有引用 `sites-enabled/*`，站点不会生效 | **尝试修复** 会添加该行 |
| **conf.d 目录存在** | Nginx 配置目录中缺少 `conf.d` | **尝试修复** 会创建它 |
| **Nginx.conf 包括 conf.d 目录** | `nginx.conf` 的 `http` 块没有引用 `conf.d` | **尝试修复** 会添加该行 |
| **Streams 目录存在** | 缺少 `streams-available` 或 `streams-enabled`。仅在 Nginx 带有 stream 模块时检查 | **尝试修复** 会创建它们 |
| **检查 nginx.conf 是否包含 streams-enabled 的目录** | `nginx.conf` 的 `stream` 块没有引用 `streams-enabled/*`。仅在带有 stream 模块时检查 | **尝试修复** 会添加该行 |

如果某项提示 **解析 nginx.conf 失败**，说明 `nginx.conf` 有语法错误。请先在服务器上运行 `nginx -t` 并改正。

### Nginx 路径 {#nginx-paths}

这些路径由 Nginx UI 向 Nginx 查询得到。如果 Nginx 未安装、不在 `$PATH` 中，或使用了其他路径，检查就会失败。请在 `app.ini` 中设置最后一列的选项，然后重启 Nginx UI。

| 项目 | 含义 | 选项 |
|---|---|---|
| **Nginx 配置目录存在** | 找不到配置目录 | [`ConfigDir`](./config-nginx#configdir) |
| **存在 Nginx 配置入口文件** | 找不到配置 | [`ConfigDir`](./config-nginx#configdir)、[`ConfigPath`](./config-nginx#configpath) |
| **Nginx PID 路径存在** | 无法得知 PID 文件的路径，因此 Nginx UI 无法判断 Nginx 是否在运行 | [`PIDPath`](./config-nginx#pidpath) |
| **Nginx Sbin 路径存在** | 找不到 Nginx 可执行文件 | [`SbinPath`](./config-nginx#sbinpath) |
| **存在 Nginx 访问日志路径** | 访问日志不存在，例如已被关闭 | [`AccessLogPath`](./config-nginx#accesslogpath) |
| **存在 Nginx 错误日志路径** | 错误日志不存在 | [`ErrorLogPath`](./config-nginx#errorlogpath) |

### Docker

| 项目 | 含义 | 修复方法 |
|---|---|---|
| **Docker Socket 存在** | 官方镜像没有挂载 `/var/run/docker.sock` | 挂载该 Socket；如果不需要在网页界面中升级，也不控制其他容器，请设置 `NGINX_UI_IGNORE_DOCKER_SOCKET=true` |
| **捆绑的 nginx-ui.conf 包含 WebSocket 反向代理修复** | `conf.d/nginx-ui.conf` 来自旧版本，在另一层代理之后 WebSocket 连接会失败 | **尝试修复**，或参见 [Docker WebSocket 修复](./docker-websocket-fix) |
| **外部 Nginx 配置目录已共享。** | Nginx 运行在另一个容器或宿主机上，看不到 Nginx UI 写入的文件 | 将同一目录以相同路径挂载到两侧，并确保 Nginx UI 可写。参见 [容器控制](./config-nginx#container-control) |

### 浏览器 {#browser}

以下项目取决于您在浏览器中使用的地址。

| 项目 | 含义 | 修复方法 |
|---|---|---|
| **WebSocket** | 浏览器无法建立 WebSocket 连接 | 参见 [WebSocket 连接失败](#websocket-connections-fail) |
| **HTTPS 协议**（黄色） | 您在 `localhost` 以外的地址上使用 HTTP。密码在网络上没有保护，Passkey 和剪贴板功能也无法使用 | [为 Nginx UI 配置 HTTPS](./nginx-proxy-example) |

## 安装向导被锁定 {#the-install-wizard-is-locked}

| 提示 | 解决方法 |
|---|---|
| **系统启动 10 分钟后不允许安装，请重启 Nginx UI。** | 安装必须在 10 分钟内完成。请重启 Nginx UI，例如执行 `systemctl restart nginx-ui` 或 `docker restart <容器>`，然后读取新的密钥 |
| **安装密钥已过期** | 同上，重启后会生成新的密钥 |
| **安装密钥无效** | 每次启动都会生成新的密钥，旧密钥随即失效。请重新读取[当前的密钥](./getting-started#getting-the-install-secret) |
| **请在安装前解决所有问题** | 系统检查中有红色项目，参见[自我检查](#self-check) |

## 无法登录 {#i-cannot-sign-in}

| 现象 | 原因与解决方法 |
|---|---|
| **用户名和密码错误** | 用户名或密码有误。管理员可以在 **用户管理** 中设置新密码。对于初始账户，请使用 [reset-password 命令](./reset-password) |
| **用户被禁止** | 账户已被停用，管理员可以重新启用。对于初始账户，`reset-password` 也会重新启用它 |
| `Max attempts` | 您的地址失败次数过多，默认为 10 分钟内 10 次。请等待该时间结束，或请管理员在 **偏好设置** > **认证** > **禁止 IP 列表** 中移除该地址 |
| **此账户只能通过单点登录来登录** | 请使用登录页上身份提供商的按钮 |
| 验证器应用的验证码被拒绝 | 请检查服务器和手机的时钟。设备无法使用时，请使用恢复代码。两者都丢失时，参见[重置丢失的凭据](./mfa#resetting-lost-credentials) |
| 所有请求都返回 `403` | 您的地址不在 [`IPWhiteList`](./config-auth#ipwhitelist) 中。来自 `127.0.0.1` 的请求始终允许，因此可以通过 SSH 隧道连接并修改该列表 |

如果所有人同时被禁止登录，说明 Nginx UI 看到的访客地址都是反向代理的地址。请将代理添加到 [`TrustedProxies`](./config-auth#trustedproxies)。

## WebSocket 连接失败 {#websocket-connections-fail}

终端、实时日志和仪表盘的实时数据都需要 WebSocket 连接。如果页面可以打开，但内容为空或连接断开，请依次检查：

1. 反向代理转发了 `Upgrade` 和 `Connection` 请求头，并使用 HTTP/1.1。请与 [Nginx 代理示例](./nginx-proxy-example)对照。
2. 反向代理通过 `Host`、`X-Forwarded-Host` 和 `X-Forwarded-Proto` 转发了公开访问地址。如果该地址与浏览器中的地址不同，例如 `https` 变成了 `http`，或缺少端口，Nginx UI 会拒绝连接。
3. 如果官方 Docker 镜像位于另一层代理之后，请应用 [Docker WebSocket 修复](./docker-websocket-fix)。
4. 如果代理无法转发公开访问地址，请将其添加到 [`WebSocketTrustedOrigins`](./config-http#websockettrustedorigins)。
5. 服务器前面的 CDN 或防火墙允许 WebSocket 连接。

如需判断问题是否出在代理上，请直接通过 Nginx UI 的端口打开它，并在那里运行自我检查。

## Nginx 无法测试、重载或重启 {#nginx-does-not-test-reload-or-restart}

Nginx UI 会显示 Nginx 的输出，其中带有 `[emerg]` 的一行会指出出错的文件和行号。在服务器上运行 `nginx -t` 可以得到相同的输出。

| 输出 | 原因与解决方法 |
|---|---|
| `[emerg] ... in /etc/nginx/...:12` | 该文件的这一行有错误，请在编辑器中改正 |
| `bind() to 0.0.0.0:80 failed (98: Address already in use)` | 端口被其他程序占用，可用 `ss -ltnp` 查找。如果它只占用某一个地址上的端口，请设置[监听地址](./config-nginx#listen-address) |
| `cannot load certificate` | 文件不存在或无法读取，请检查站点的证书 |
| `host not found in upstream` | Nginx 无法解析代理目标的名称，请检查名称和服务器的 DNS，或使用上游组[在运行时解析](./upstreams#servers-with-a-domain-name) |
| `Permission denied` | Nginx UI 的运行权限不足。安装脚本会让它以 `root` 运行 |
| 找不到 `start-stop-daemon` | [`RestartCmd`](./config-nginx#restartcmd) 调用了系统中没有的程序。如果 Nginx 由 systemd 管理，请删除此选项，或将其设为 `systemctl restart nginx`。如果 Nginx 在其他容器中运行，请设置在该容器中可用的命令 |
| 在此系统上找不到重启 Nginx 的默认方式 | 系统中没有 `start-stop-daemon`，且 Nginx UI 找不到运行此 Nginx 的 systemd 单元。请检查 [`PIDPath`](./config-nginx#pidpath) 和 [`SbinPath`](./config-nginx#sbinpath)，或设置 [`RestartCmd`](./config-nginx#restartcmd)。如果 Nginx 是手动启动的，请将其停止，再执行 `systemctl start nginx` |
| Nginx 正在运行，但 **控制 Nginx** 显示 **已停止** | PID 文件不正确，请设置 [`PIDPath`](./config-nginx#pidpath) |
| 在 Nginx UI 中重启后，`systemctl status nginx` 显示 Nginx 已停止 | 请将 `RestartCmd` 设为 `systemctl restart nginx` |

对已停止的 Nginx 执行重载会将其启动。如果重载后新的监听地址没有生效，请重启 Nginx。

## 站点没有响应 {#a-site-does-not-respond}

1. 站点在 **网站管理** 中的状态为 **启用**。
2. 自我检查中的 **Nginx.conf 包含 sites-enabled 目录** 为绿色。
3. 域名指向这台服务器，并且防火墙允许 80 和 443 端口。使用 Docker 时，这两个端口都已映射。
4. 在 Nginx 错误日志中查看该请求是否有报错，参见[日志](./logs)。

## 查看日志 {#find-the-logs}

Nginx UI 将日志输出到控制台，由服务管理器保存。

| 安装方式 | 命令 |
|---|---|
| Linux 安装脚本（systemd） | `journalctl -u nginx-ui -n 200` |
| Docker | `docker logs --tail 200 <容器>` |
| Kubernetes | `kubectl logs -n nginx-ui deployment/nginx-ui` |
| Homebrew | `tail -n 200 $(brew --prefix)/var/log/nginx-ui.log $(brew --prefix)/var/log/nginx-ui.err.log` |
| OpenWrt | `logread -e nginx-ui` |
| Windows 和可执行文件 | 运行 Nginx UI 的窗口 |

遇到意外错误时，网页界面只显示 `Server Error`，详细信息在日志中。如需更多输出，请将 [`RunMode`](./config-server#runmode) 设为 `debug` 并重启 Nginx UI。该模式会记录所有数据库查询，排查结束后请改回原值。

Nginx 自身的日志是单独的文件，参见[日志](./logs)。

## 反馈问题 {#report-a-problem}

请先搜索[已有的 issue](https://github.com/0xJacky/nginx-ui/issues)。如果是新问题，请提交 issue 并附上：

- **系统** > **关于** 中的 Nginx UI 版本，以及 `nginx -V` 的输出
- 操作系统、架构和安装方式
- 浏览器
- 重现步骤、预期结果和实际结果
- 自我检查中的红色项目
- 问题发生时的日志

::: warning 警告
issue 是公开的。请删除密码、令牌、`app.ini` 中的密钥、私钥，以及您不想公开的域名和地址。安全问题请按照[安全策略](https://github.com/0xJacky/nginx-ui/security/policy)报告，不要提交 issue。
:::

## 相关内容 {#related}

- [即刻开始](./getting-started)
- [Nginx 设置](./config-nginx)
- [Nginx 代理示例](./nginx-proxy-example)
- [重置密码](./reset-password)
