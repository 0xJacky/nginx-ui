# 使用 Homebrew 安装

此方法适用于 macOS，以及已经使用 Homebrew 的 Linux。

## 前提条件 {#prerequisites}

- **macOS**：macOS 11 Big Sur 或更高版本（Intel 或 Apple Silicon）
- **Linux**：x86_64 或 ARM64，并且需要 C 编译器，否则 Homebrew 会拒绝安装。在 Debian 和 Ubuntu 上请运行 `sudo apt install build-essential`
- [Homebrew](https://brew.sh/)
- Nginx，例如通过 `brew install nginx` 安装

## 安装 {#installation}

1. 安装 Nginx UI。该命令还会添加 `0xjacky/tools` tap，并创建默认的 `app.ini`。

   ```bash
   brew install 0xjacky/tools/nginx-ui
   ```

2. 在 macOS 上，先[指定 Nginx 的位置](#set-the-restart-command-for-nginx)。

3. 启动服务：

   ```bash
   brew services start nginx-ui
   ```

4. 读取安装密钥，它在启动后 10 分钟内有效：

   ```bash
   cat $(brew --prefix)/etc/nginx-ui/.install_secret
   ```

5. 打开 `http://localhost:9000` 并[完成安装向导](./getting-started#finish-the-install-wizard)。

如需查看已安装的版本，请运行 `nginx-ui --version`。

## 服务管理 {#service-management}

| 操作 | 命令 |
|---|---|
| 立即启动，并在每次登录时启动 | `brew services start nginx-ui` |
| 仅本次启动 | `brew services run nginx-ui` |
| 停止 | `brew services stop nginx-ui` |
| 重启 | `brew services restart nginx-ui` |
| 查看状态和日志文件 | `brew services info nginx-ui` |

## 手动运行 {#running-manually}

请先停止服务，然后使用相同的配置启动 Nginx UI：

```bash
nginx-ui -config $(brew --prefix)/etc/nginx-ui/app.ini
```

不带 `-config` 时，Nginx UI 会使用当前目录下的 `app.ini`，不存在时会创建该文件。

## 配置 {#configuration}

| 内容 | 路径 |
|---|---|
| 配置文件 | `$(brew --prefix)/etc/nginx-ui/app.ini` |
| 数据库、安装密钥和插件 | `$(brew --prefix)/etc/nginx-ui/` |
| 日志 | `$(brew --prefix)/var/log/nginx-ui.log`, `$(brew --prefix)/var/log/nginx-ui.err.log` |

`brew --prefix` 在 Apple Silicon 上为 `/opt/homebrew`，在 Intel 上为 `/usr/local`，在 Linux 上为 `/home/linuxbrew/.linuxbrew`。

默认的 `app.ini` 内容如下：

```ini
[app]
PageSize = 10

[server]
Host = 0.0.0.0
Port = 9000
RunMode = release

[cert]
HTTPChallengePort = 9180

[terminal]
StartCmd = login
```

修改文件后请重启服务。所有选项参见[配置参考](./config-server)。

### 指定 Nginx 的位置 {#set-the-restart-command-for-nginx}

以 Homebrew 服务运行的程序看不到 Homebrew 目录中的程序。如果不填写完整路径，Nginx UI 会找不到 Nginx，安装向导的系统检查中会出现红色项目。macOS 也没有 Nginx UI 默认用来重启 Nginx 的程序。请在 `app.ini` 中添加以下内容，然后重启 Nginx UI：

```ini
[nginx]
SbinPath   = /opt/homebrew/bin/nginx
RestartCmd = /opt/homebrew/bin/brew services restart nginx
```

以上是 Apple 芯片的路径。在其他系统上，请把 `/opt/homebrew` 替换为 `brew --prefix` 的输出。

## 更新 {#updating}

```bash
brew update
brew upgrade nginx-ui
brew services restart nginx-ui
```

## 卸载 {#uninstallation}

```bash
brew services stop nginx-ui
brew uninstall nginx-ui
brew untap 0xjacky/tools   # 可选
```

配置和数据库会保留在磁盘上。如需一并删除，请移除以下目录：

::: warning
此操作会永久删除 Nginx UI 的设置、用户和数据库，Nginx 配置不受影响。请先备份需要的内容。
:::

```bash
rm -rf $(brew --prefix)/etc/nginx-ui $(brew --prefix)/var/nginx-ui
```

## 故障排查 {#troubleshooting}

| 问题 | 解决方法 |
|---|---|
| 服务无法启动 | 查看错误日志，或[手动运行 Nginx UI](#running-manually) 查看报错 |
| 端口 `9000` 或 `9180` 被占用 | 用 `lsof -i :9000` 查找占用的程序，或修改 `app.ini` 中的 `Port` 或 `HTTPChallengePort` |
| 保存或重载时提示 `Permission denied` | 服务以您的用户身份运行，该用户需要对 Nginx 配置目录有写权限 |

其他问题参见[故障排查](./troubleshooting)。

## 后续步骤 {#next-steps}

- [创建第一个站点](./first-site)
- [Nginx 代理示例](./nginx-proxy-example)
- [备份与恢复](./backup-restore)
