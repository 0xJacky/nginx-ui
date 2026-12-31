# 安装脚本

此脚本在 Linux 上将 Nginx UI 安装为服务，并管理同一台机器上的 Nginx。其他系统请在[即刻开始](./getting-started#installation)中选择其他安装方式。

请以 `root` 身份运行脚本。OpenWrt 没有自带 `bash`，请先运行 `apk add bash curl`。它支持 systemd、OpenRC、OpenWrt 和 init.d，以及使用 `apt`、`dnf`、`yum`、`zypper`、`pacman`、`opkg` 或 `apk` 的系统。

## 安装或升级 {#install-or-upgrade}

### `install.sh install`

安装或更新 Nginx UI。

### 用法 {#usage}

```shell
install.sh install [OPTIONS]
```

### 选项 {#options}

| 选项                    |                                                                                       |
|-----------------------|---------------------------------------------------------------------------------------|
| `-l, --local <file>`  | 从本地文件安装 Nginx UI (`string`)                                                           |
| `-p, --proxy <url>`   | 通过代理服务器下载 (`string`)<br/>例如：`-p http://127.0.0.1:8118` 或 `-p socks5://127.0.0.1:1080` |
| `-r, --reverse-proxy` | 通过反向代理服务器下载 (`string`)<br/>例如：`-r https://cloud.nginxui.com/`                               |
| `-c, --channel <channel>` | 指定版本通道 (`string`)<br/>可用通道：`stable`（默认）、`prerelease`、`dev` |

#### 版本通道 {#version-channels}

| 通道         | 描述                                                      |
|------------|-----------------------------------------------------------|
| `stable`   | 最新稳定版本（默认） - 推荐用于生产环境                                |
| `prerelease` | 最新预发布版本 - 包含正在测试的新功能，将在稳定版本发布前进行验证                |
| `dev`      | 来自 dev 分支的最新开发构建 - 包含最新功能但可能不稳定                   |

### 快速使用 {#quick-usage}

::: code-group

```shell [稳定版（默认）]
# 安装最新稳定版本
bash -c "$(curl -L https://cloud.nginxui.com/install.sh)" @ install
```

```shell [预发布版]
# 安装最新预发布版本
bash -c "$(curl -L https://cloud.nginxui.com/install.sh)" @ install --channel prerelease
```

```shell [开发版]
# 安装最新开发构建
bash -c "$(curl -L https://cloud.nginxui.com/install.sh)" @ install --channel dev
```

:::

### 文件位置 {#files}

| 内容 | 路径 | OpenWrt 上的路径 |
|---|---|---|
| 可执行文件 | `/usr/local/bin/nginx-ui` | `/usr/bin/nginx-ui` |
| `app.ini`、数据库、安装密钥和插件 | `/usr/local/etc/nginx-ui/` | `/etc/nginx-ui/` |

更新时会保留已有的 `app.ini` 和数据库。

您可以通过环境变量 `DATA_PATH` 指定其他目录。服务文件使用默认路径启动 Nginx UI，因此还需要修改服务文件中的路径。

### 安装之后 {#after-the-installation}

1. 复制脚本结束时打印的安装密钥。如果错过了，可以从文件中读取。密钥在启动后 10 分钟内有效：

   ```shell
   cat /usr/local/etc/nginx-ui/.install_secret
   ```

2. 打开 `http://<your_server_ip>:9000` 并[完成安装向导](./getting-started#finish-the-install-wizard)。

如果端口 `9000` 或用于 HTTP-01 证书的端口 `9180` 已被占用，请修改 `app.ini` 中 `[server]` 分区的 `Port` 或 `[cert]` 分区的 `HTTPChallengePort`，然后重启服务。所有选项参见[配置参考](./config-server)。

在 Debian 和 Ubuntu 上，如果 Nginx 由 systemd 管理，还请将 [`RestartCmd`](./config-nginx#restartcmd) 设为 `nginx -t && systemctl restart nginx`。

## 卸载 {#remove}

### `install.sh remove`

卸载 Nginx UI。

### 用法 {#usage-1}

```shell
install.sh remove [OPTIONS]
```

### 选项 {#options-1}

| 选项        |                                       |
|-----------|---------------------------------------|
| `--purge` | 删除所有 Nginx UI 文件，包括日志、配置等 (`boolean`) |

### 快速使用 {#quick-usage-1}

::: code-group

```shell [移除]
# 删除 Nginx UI，但不包括配置和数据库文件
bash -c "$(curl -L https://cloud.nginxui.com/install.sh)" @ remove
```

```shell [清除]
# 删除所有 Nginx UI 文件，包括配置和数据库文件
bash -c "$(curl -L https://cloud.nginxui.com/install.sh)" @ remove --purge
```

:::

## 帮助 {#help}

### `install.sh help`

显示可用选项。

### 用法 {#usage-2}

```shell
install.sh help
```

### 快速使用 {#quick-usage-2}

```shell
bash -c "$(curl -L https://cloud.nginxui.com/install.sh)" @ help
```

## 控制服务 {#control-service}

通过此脚本，Nginx UI 将作为服务安装。安装脚本会检测您系统的服务管理器并设置相应的服务控制机制。

### Systemd

如果您的系统使用 systemd，请使用以下 `systemctl` 命令对其进行控制：

::: code-group

```shell [启动]
systemctl start nginx-ui
```

```shell [停止]
systemctl stop nginx-ui
```

```shell [重启]
systemctl restart nginx-ui
```

```shell [显示状态]
systemctl status nginx-ui
```

```shell [开机启动]
systemctl enable nginx-ui
```

:::

### OpenRC

如果您的系统使用 OpenRC，请使用以下 `rc-service` 命令对其进行控制：

::: code-group

```shell [启动]
rc-service nginx-ui start
```

```shell [停止]
rc-service nginx-ui stop
```

```shell [重启]
rc-service nginx-ui restart
```

```shell [显示状态]
rc-service nginx-ui status
```

```shell [开机启动]
rc-update add nginx-ui default
```

:::

### OpenWrt

如果您的系统使用 OpenWrt init 脚本，请使用以下 `/etc/init.d` 命令对其进行控制：

::: code-group

```shell [启动]
/etc/init.d/nginx-ui start
```

```shell [停止]
/etc/init.d/nginx-ui stop
```

```shell [重启]
/etc/init.d/nginx-ui restart
```

```shell [显示状态]
/etc/init.d/nginx-ui status
```

```shell [开机启动]
/etc/init.d/nginx-ui enable
```

```shell [禁用开机启动]
/etc/init.d/nginx-ui disable
```

:::

### Init.d

如果您的系统使用传统的 init.d 脚本，请使用以下命令对其进行控制：

::: code-group

```shell [启动]
/etc/init.d/nginx-ui start
```

```shell [停止]
/etc/init.d/nginx-ui stop
```

```shell [重启]
/etc/init.d/nginx-ui restart
```

```shell [显示状态]
/etc/init.d/nginx-ui status
```

:::
