# Nginx

本节介绍 Nginx UI 所管理的 Nginx 实例的路径、日志文件和控制命令。

监听地址、stub status 端口和维护页面可以在 **偏好设置** > **Nginx** 中修改。路径和命令在那里是只读的：请在 `app.ini` 的 `[nginx]` 分区或通过[环境变量](./env#nginx)设置，然后重启 Nginx UI。

```ini
[nginx]
ConfigDir       = /etc/nginx
LogDirWhiteList = /var/log/nginx,/var/log/sites
RestartCmd      = systemctl restart nginx
```

::: tip 提示
自 v2.0.0-beta.3 版本起，我们将 `nginx_log` 配置项改名为 `nginx`。
:::

## 日志 {#logs}

### AccessLogPath

- 类型：`string`

此选项用于设置默认访问日志的路径，您可以在日志查看器中查看该日志。

留空时，Nginx UI 从 `nginx -V` 的输出中获取路径。如果该路径不是普通文件，则改为从 `nginx -T` 的输出中获取。

### ErrorLogPath

- 类型：`string`

此选项用于设置默认错误日志的路径。留空时，查找方式与 `AccessLogPath` 相同。

### LogDirWhiteList

- 类型：`[]string`
- 版本：`>= v2.0.0-beta.36`
- 示例：`/var/log/nginx,/var/log/sites`

此选项用于列出额外允许读取日志的目录。

`AccessLogPath` 和 `ErrorLogPath` 所在的目录以及 Nginx 的 prefix 目录始终允许读取。Nginx UI 拒绝打开其他位置的日志，因此如果站点把日志写到别处，请在这里添加相应目录。

## 服务监控与控制 {#service-monitoring-and-control}

在本节中，我们将会介绍 Nginx UI 中关于 Nginx 服务的监控和控制命令的配置选项。

### ConfigDir
- 类型：`string`

此选项用于设置 Nginx 配置目录的路径，`sites-available`、`sites-enabled` 和 `conf.d` 都位于该目录中。

留空时，Nginx UI 从 `nginx -V` 的输出中获取该目录；输出中没有时使用 `/etc/nginx`。

### ConfigPath
- 类型：`string`
- 环境变量：`NGINX_UI_NGINX_CONFIG_PATH`
- 示例：`/etc/nginx/nginx.conf`

此选项用于设置主配置文件的路径。留空时，Nginx UI 从 `nginx -V` 的输出中获取该路径；输出中没有时使用配置目录下的 `nginx.conf`。

### PIDPath
- 类型：`string`

此选项用于设置 Nginx PID 文件的路径。Nginx UI 通过该文件判断 Nginx 是否正在运行。

留空时，Nginx UI 从 `nginx -V` 或 `nginx -T` 的输出中获取该路径，然后依次查找 `/var/run/nginx.pid`、`/run/nginx.pid` 和 `/tmp/nginx.pid`。

### SbinPath
- 类型：`string`
- 版本：`>= v2.1.10`

此选项用于设置 Nginx 可执行文件的路径。留空时，Nginx UI 在 `$PATH` 中查找 `nginx`。

### TestConfigCmd
- 类型：`string`
- 默认值：`nginx -t`

此选项用于设置 Nginx 测试配置的命令。

### ReloadCmd
- 类型：`string`
- 默认值：`nginx -s reload`

此选项用于设置 Nginx 重新加载配置的命令。

### RestartCmd
- 类型：`string`

此选项用于设置重启 Nginx 的命令。当 Nginx 未运行而您执行重载时，Nginx UI 也会使用此命令。

::: tip 提示
在 Debian、Ubuntu 等有 `start-stop-daemon` 的系统上，如果 Nginx 由 systemd 管理，请将此选项设为 `nginx -t && systemctl restart nginx`。
否则在 Nginx UI 中重启 Nginx 后，systemd 无法得知 Nginx 的真实状态。在其他使用 systemd 的系统上，请将其留空。
:::

若此选项为空，Nginx UI 使用以下命令停止正在运行的 Nginx：

```bash
start-stop-daemon --stop --quiet --oknodo --retry=TERM/30/KILL/5 --pidfile $PID
```

然后使用以下命令启动 Nginx：

```bash
start-stop-daemon --start --quiet --pidfile $PID --exec $SBIN_PATH
```

如果找不到 Nginx 可执行文件，则改为执行 `nginx`。

AlmaLinux、Rocky Linux、RHEL 和 Fedora 等系统没有 `start-stop-daemon`。在这些系统上，如果同时满足以下条件，Nginx UI 会先测试配置，再用 `systemctl restart` 重启 Nginx 的 systemd 单元：

- 系统由 systemd 运行。
- 该单元启动的正是 Nginx UI 使用的 Nginx 可执行文件，参见 [`SbinPath`](#sbinpath)。
- Nginx 已停止，或其 PID 文件记录的是该单元的主进程，参见 [`PIDPath`](#pidpath)。

正在运行的 Nginx 可以属于任意名称的单元；Nginx 已停止时，只使用 `nginx.service`。Nginx UI 需要有重启该单元的权限，因此请以 `root` 运行。如果该单元使用其他配置文件启动 Nginx，请设置 [`TestConfigCmd`](#testconfigcmd)，以便测试同一个文件。以上仅适用于同一系统中的 Nginx，不适用于其他容器中的 Nginx。

在没有 `start-stop-daemon` 的其他情况下（例如 macOS 和 Windows），重启会失败，Nginx 保持原状，直到您设置此选项。对于同一系统中的 Nginx，此时 **偏好设置** > **Nginx** 中的重启命令显示为 **未设置**。

在官方 Docker 镜像中，此选项为空时等同于 `nginx -s stop`：镜像内的进程管理器会重新启动 Nginx。请勿在那里设置会自行启动 Nginx 的命令。

::: tip 通过 SSH 管理宿主机模式
在通过 SSH 管理宿主机模式下，非空的 `TestConfigCmd`、`ReloadCmd` 或 `RestartCmd` 会以 SSH 用户身份通过 `/bin/sh -c` 在宿主机上执行。留空时，Nginx UI 会使用宿主机的 nginx 可执行文件进行测试，并通过 systemd 或 launchd 重载或重启。参见 [在 Docker 中管理宿主机 Nginx](manage-host-nginx-from-docker.md)。
:::

### StubStatusPort
- 类型：`uint`
- 默认值：`51820`
- 版本：`>= v2.0.0-rc.6`

此选项用于设置 Nginx stub status 模块的端口。stub status 模块提供了 Nginx 的基本状态信息，Nginx UI 使用这些信息来监控服务器的性能。

::: tip 提示
请确保您设置的端口未被其他服务占用。
:::

## 监听地址 {#listen-address}

这些选项用于设置 Nginx UI 生成的 `listen` 指令所绑定的地址，适用于默认站点模板、快速配置、启用 HTTPS 时添加的 server、“启用 TLS”开关以及 Ingress。您可以在 **偏好设置** > **Nginx** 中进行设置；当 Nginx 与 Nginx UI 运行在同一台机器上时，界面会列出网络接口的地址供选择。

当主机有多个地址，且其他服务在其中一个地址上占用了 80 或 443 端口时，这些选项非常有用。此时通配的 `listen 443 ssl;` 会因 `Address already in use` 而绑定失败，而 `listen 192.0.2.10:443 ssl;` 只占用 Nginx 自己地址上的端口。

已有站点不会被修改：这些设置只作用于之后由 Nginx UI 生成的 server。

::: warning 警告
只要某个端口上仍有任意 server 监听某一地址族的通配地址（IPv4 为 `listen 443 ssl;`，IPv6 为 `listen [::]:443 ssl;`），Nginx 就只会为该端口和该地址族绑定通配套接字，并通过它处理该地址族的所有具体地址（参见 [`listen`](https://nginx.org/en/docs/http/ngx_http_core_module.html#listen) 的 `bind` 参数）。IPv4 与 IPv6 分别处理：残留的 `listen 443 ssl;` 会继续造成 IPv4 冲突，但不影响 `ListenIPv6`。因此，已有站点以及发行版自带的默认 server 也需要改用所配置的地址，例如 `listen 192.0.2.10:80;`。
:::

::: tip 提示
如果同一端口之前绑定在通配地址上，Nginx 需要重启（而不是重载）才能应用新的绑定地址。
:::

### ListenIPv4
- 类型：`string`
- 默认值：空
- 环境变量：`NGINX_UI_NGINX_LISTEN_IPV4`
- 示例：`192.0.2.10`

生成的 `listen` 指令使用的 IPv4 地址，例如 `listen 192.0.2.10:80;` 和 `listen 192.0.2.10:443 ssl;`。留空时监听所有 IPv4 地址：`listen 80;` 和 `listen 443 ssl;`。

### ListenIPv6
- 类型：`string`
- 默认值：空
- 环境变量：`NGINX_UI_NGINX_LISTEN_IPV6`
- 示例：`2001:db8::10`

生成的 `listen` 指令使用的 IPv6 地址，例如 `listen [2001:db8::10]:80;`。留空时监听所有 IPv6 地址：`listen [::]:80;` 和 `listen [::]:443 ssl;`。

## 维护页面 {#maintenance-page}

### MaintenanceDir
- 类型：`string`
- 默认值：`/etc/nginx/maintenance`
- 环境变量：`NGINX_UI_NGINX_MAINTENANCE_DIR`

此选项用于设置 Nginx UI 读取自定义维护页面模板的目录。若留空，则使用 `/etc/nginx/maintenance`。

### MaintenanceTemplate
- 类型：`string`
- 环境变量：`NGINX_UI_NGINX_MAINTENANCE_TEMPLATE`
- 示例：`maintenance.html`

此选项用于为 Nginx UI 维护页面选择自定义 HTML 模板。您可以通过环境变量设置，也可以在 **偏好设置** > **Nginx** 中设置。

此配置只使用文件名，配置值中的路径部分会被忽略。Nginx UI 按以下顺序从维护目录加载模板：

1. `<MaintenanceDir>/<站点名称>.<文件名>`，即该站点专属的模板；
2. `<MaintenanceDir>/<文件名>`，即所有站点共用的通用模板。

例如当 `MaintenanceTemplate=maintenance.html` 时，站点 `example.com` 会优先尝试 `/etc/nginx/maintenance/example.com.maintenance.html`，匹配不到时降级为 `/etc/nginx/maintenance/maintenance.html`。

如果此选项为空、文件不可读或文件内容为空，Nginx UI 将回退到内置维护页面模板。

对于 Docker 部署，请将宿主机目录挂载到维护目录，并将模板文件放在该目录中：

```yaml
services:
  nginx-ui:
    image: uozi/nginx-ui:latest
    volumes:
      - ./maintenance:/etc/nginx/maintenance
    environment:
      - NGINX_UI_NGINX_MAINTENANCE_TEMPLATE=maintenance.html
```

### MaintenanceHost
- 类型：`string`
- 默认值：空
- 版本：`>= v2.6.0`
- 环境变量：`NGINX_UI_NGINX_MAINTENANCE_HOST`
- 示例：`http://192.0.2.20:9000`

此选项用于设置提供维护页面的服务器。留空时，Nginx 从本机上的这个 Nginx UI 实例获取页面。如果 Nginx 需要通过其他地址访问 Nginx UI，例如两者位于不同的容器中，请设置此选项。

取值由 `http://` 或 `https://`、主机名或 IP 地址以及可选的端口组成，不能包含路径。

### MaintenanceBypassIP
- 类型：`string`
- 默认值：空
- 版本：`>= v2.6.0`
- 环境变量：`NGINX_UI_NGINX_MAINTENANCE_BYPASS_IP`
- 示例：`203.0.113.10`

站点处于维护模式时，来自该 IPv4 或 IPv6 地址的请求仍会访问原站点，方便您测试改动。仅支持单个地址。

## 容器控制 {#container-control}

在本节中，我们将会介绍 Nginx UI 中关于控制运行在另一个 Docker 容器中的 Nginx 服务的配置选项。

<Diagram name="two-containers" />

### ContainerName
- 类型：`string`
- 版本：`>= v2.0.0-rc.6`

此选项用于指定运行 Nginx 的 Docker 容器名称。

如果此选项为空，Nginx UI 将控制本机或当前容器内的 Nginx 服务。

如果此选项不为空，Nginx UI 将控制运行在指定容器中的 Nginx 服务。

::: tip 提示
如果使用 Nginx UI 官方容器，想要控制另外一个容器里的 Nginx，务必将宿主机内的 docker.sock 映射到 Nginx UI 官方容器中。

例如：`-v /var/run/docker.sock:/var/run/docker.sock`

Nginx UI 通过自身的文件系统读写 Nginx 配置和日志文件。请将相同的配置和日志目录以相同路径挂载到两个容器中。配置目录在 Nginx UI 容器中必须可写，在 Nginx 容器中可以保持只读。映射 `docker.sock` 和设置 `ContainerName` 只会将状态检查和控制命令转发到另一个容器，不会自动共享文件或转发业务流量。
:::

## 通过 SSH 控制宿主机 Nginx {#host-ssh-control}

对于 Nginx UI 运行在 Docker 容器中、而 Nginx 以原生方式安装在宿主机上的部署场景，Nginx UI 提供了第三种控制模式，通过 SSH 执行命令，并使用 SFTP 或绑定挂载进行文件 I/O。该模式支持 Linux systemd 服务和 macOS Homebrew launchd 服务。

### 限制 {#constraints}

::: warning 限制
- **仅限同一宿主机**：Nginx UI 容器与目标 nginx 进程必须在同一台物理机或虚拟机上。如需多主机管理，请参阅 [使用集群节点管理多主机 Nginx](manage-multi-host-nginx-with-cluster.md)。
- Linux 上的 nginx 必须由 systemd 管理，并允许 SSH 用户通过免密码 `sudo -n` 调用一组受限命令。
- macOS 上的 nginx 必须作为 Homebrew 用户服务运行；SSH 用户必须是拥有 `homebrew.mxcl.nginx` 的登录用户，并且不会使用 sudo。
:::

### 快速开始 {#quick-start}

1. 在 Web 界面中，前往 **偏好设置** > **Nginx**，将 **Nginx 控制模式** 设为 **宿主机（通过 SSH）**，并打开配置向导。
2. 按照五步配置向导操作（**SSH 目标**、**信任与测试**、**检测平台**、**访问与安装**、**验证**）：选择或生成密钥对、信任主机密钥并测试连接、检测服务管理器和 nginx 路径、选择文件访问模式并应用生成的容器与宿主机片段，然后执行验证。
3. 所有检查通过后，保存配置。

也可以使用命令行：

```bash
nginx-ui host-setup print --host-address host.docker.internal:22 --host-user nginxui --access-mode sftp
nginx-ui host-setup test
```

### 配置字段 {#configuration-fields}

这些配置项位于 `app.ini` 的 `[nginx]` 分区。`SbinPath` 自 v2.1.10 起可用，其余自 v2.6.0 起可用。

| 配置项 | 描述 |
|---|---|
| `HostMode` | 设置为 `ssh` 以启用此模式 |
| `HostAccessMode` | `sftp` 或 `mounted`。SSH 模式下必填：容器通过 SFTP 还是通过 bind mount 访问宿主机 nginx 文件 |
| `HostKeySource` | `generated`、`existing` 或 `provided`：SSH 私钥的来源。留空时，使用默认私钥路径视为 `generated`，其他路径视为 `existing` |
| `HostAddress` | 远程 `host:port` |
| `HostUser` | 宿主机上的 SSH 用户 |
| `HostPrivateKeyPath` | 容器内的私钥路径。默认为 `/etc/nginx-ui/host_key` |
| `HostKnownHostsPath` | 容器内的 known_hosts 允许列表路径。默认为 `/etc/nginx-ui/known_hosts` |
| `HostSudoPrefix` | 特权命令前缀。默认值为 `sudo -n`。使用 launchd 时不生效 |
| `HostServiceManager` | `systemd`（默认）或 `launchd` |
| `HostSystemdUnitName` | 默认为 `nginx.service` |
| `HostSystemctlPath` | 默认为 `/bin/systemctl` |
| `HostLaunchdService` | 默认为 `homebrew.mxcl.nginx` |
| `HostLaunchctlPath` | 默认为 `/bin/launchctl` |
| `HostConfigDir` | 宿主机侧 nginx 配置目录 |
| `HostLogDir` | 宿主机侧 nginx 日志目录 |
| `SbinPath` | SSH 模式下可选：宿主机上的 nginx 可执行文件。留空时，Nginx UI 会解析服务管理器的默认值（systemd 为 `/usr/sbin/nginx`，launchd 为 `/opt/homebrew/opt/nginx/bin/nginx`），并在保存控制设置时写入。生成的 sudoers 允许列表会精确匹配解析后的路径 |

另请参阅：[在 Docker 中管理宿主机 Nginx](manage-host-nginx-from-docker.md) 和 [使用集群节点管理多主机 Nginx](manage-multi-host-nginx-with-cluster.md)。
