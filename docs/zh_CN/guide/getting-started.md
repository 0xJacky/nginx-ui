# 即刻开始

本页带您从零开始，直到首次登录：

1. [选择安装方式](#installation)并安装 Nginx UI。
2. [获取安装密钥](#getting-the-install-secret)。
3. 在启动后 10 分钟内[完成安装向导](#finish-the-install-wizard)。
4. 首次登录时[设置两步验证](#two-factor-authentication-on-the-first-sign-in)。
5. [创建第一个站点](./first-site)。

## 尝试一下 {#try-it-now}

无需安装，您可以直接在[演示站点](https://demo.nginxui.com)中试用 Nginx UI。

- 用户名：`admin`
- 密码：`admin`

## 使用前注意 {#before-use}

如果使用 Docker 镜像，请跳过本节，镜像已经按此方式配置好。

Nginx UI 遵循 Debian 的目录结构：站点保存在 Nginx 配置目录下的 `sites-available` 中，启用的站点会链接到 `sites-enabled`。如果您的 `nginx.conf` 没有引用这些目录（在 Debian 和 Ubuntu 以外的系统上很常见），请在 `http` 块中添加：

```nginx
http {
    # ...
    include /etc/nginx/conf.d/*.conf;
    include /etc/nginx/sites-enabled/*;
}
```

安装向导也会检查这一项，并可以为您添加。

## 安装 {#installation}

| 您的系统 | 安装方式 |
|---|---|
| Linux，管理主机上的 Nginx | [安装脚本](./install-script-linux) |
| Docker，使用容器内的 Nginx | [Docker 镜像](#install-with-docker) |
| 已安装 Homebrew 的 macOS 或 Linux | [Homebrew](./install-homebrew) |
| Windows | [Winget](./install-winget) |
| Kubernetes | [Helm Chart](./install-kubernetes) |
| OpenWrt 25.12 或更高版本 | [APK 软件源](./install-openwrt) |
| Unraid | [Community Applications 模板](./install-unraid) |
| 其他情况 | [下载发行版](https://github.com/0xJacky/nginx-ui/releases/latest)并[直接运行可执行文件](#run-executable-directly)，或[自行构建](./build) |

除 Docker 镜像外，您需要先安装好 Nginx。

## 使用 Homebrew 安装 {#install-with-homebrew}

```bash
brew install 0xjacky/tools/nginx-ui
brew services start nginx-ui
```

Nginx UI 监听端口 `9000`。文件路径、更新和卸载方法参见 [使用 Homebrew 安装](./install-homebrew)。

## 使用 Docker {#install-with-docker}

镜像 [uozi/nginx-ui](https://hub.docker.com/r/uozi/nginx-ui) 基于 Nginx 官方镜像构建，包含 Nginx 和 Nginx UI，可以取代宿主机上的 Nginx。

::: tip 提示
如需管理宿主机上的 Nginx，请使用[安装脚本](./install-script-linux)，或参照[在 Docker 中管理宿主机 Nginx](./manage-host-nginx-from-docker) 让容器连接宿主机。
:::

```mermaid
flowchart LR
  accTitle: 官方镜像的内部结构
  accDescr: 浏览器访问宿主机的 8080 和 8443 端口，它们映射到容器中 Nginx 的 80 和 443 端口。Nginx 把请求转发到 9000 端口的 Nginx UI，同时也提供您自己的站点。
  B["浏览器"] -->|"宿主机端口<br/>8080, 8443"| N
  subgraph C["容器"]
    N["Nginx<br/>:80, :443"] --> U["Nginx UI<br/>:9000"]:::ui
    N --> S["您的站点"]
  end
```

### Docker 部署示例 {#docker-deploy-example}

```bash
docker run -dit \
  --name=nginx-ui \
  --restart=always \
  -e TZ=Etc/UTC \
  -v /srv/nginx:/etc/nginx \
  -v /srv/nginx-ui:/etc/nginx-ui \
  -v /var/www:/var/www \
  -v /var/run/docker.sock:/var/run/docker.sock \
  -p 8080:80 -p 8443:443 \
  uozi/nginx-ui:latest
```

打开 `http://<your_server_ip>:8080`。容器内的 Nginx 监听 `80` 和 `443` 端口，并把 `80` 端口的请求转发给 Nginx UI。如需让它在标准端口上提供站点服务，请改为映射 `80:80` 和 `443:443`。

| 挂载 | 用途 |
|---|---|
| `/etc/nginx` | Nginx 配置。首次启动时该目录必须为空，容器才能写入初始配置 |
| `/etc/nginx-ui` | `app.ini`、数据库、安装密钥和插件。请务必保存在卷上 |
| `/var/www` | 站点的静态文件 |
| `/var/run/docker.sock` | 用于升级 Nginx UI 自身的容器，以及控制另一个容器中的 Nginx |

::: warning 警告
能够访问 Docker Socket 等同于拥有宿主机的 root 权限。如果不需要这些功能，请去掉该挂载并添加 `-e NGINX_UI_IGNORE_DOCKER_SOCKET=true`。没有此变量时，缺少 Socket 会导致系统检查失败，安装向导无法继续。
:::

镜像内置了官方 DNS-01 插件，首次启动时会自动安装。

## 通过执行文件运行 {#run-executable-directly}

手动运行可执行文件仅适用于测试。长期使用时，请将其设置为服务，或使用[安装脚本](./install-script-linux)。

### 配置 {#config}

```shell
printf '[server]\nPort = 9000\n' > app.ini
```

::: tip 提示
没有 `app.ini` 时 Nginx UI 也能启动，此时它监听端口 `9000` 并创建该文件。
:::

### 运行 {#run}

::: code-group

```shell [终端]
./nginx-ui -config app.ini
```

```shell [后台]
nohup ./nginx-ui -config app.ini -pidfile nginx-ui.pid &
```

:::

### 停止 {#stop}

::: code-group

```shell [终端]
^C   # Ctrl+C
```

```shell [后台]
kill -TERM "$(cat nginx-ui.pid)"
```

:::

## 获取安装密钥 {#getting-the-install-secret}

安装向导会要求输入一次性密钥，以确保只有能访问服务器的人才能完成安装。安装完成之前，Nginx UI 每次启动都会生成新的密钥，并保存在 `app.ini` 同目录下的 `.install_secret` 中。

| 安装方式 | 查看位置 |
|---|---|
| Linux 安装脚本 | 脚本结束时会打印。之后可查看 `/usr/local/etc/nginx-ui/.install_secret`，如果设置了 `DATA_PATH`，则为 `$DATA_PATH/.install_secret` |
| Homebrew | `$(brew --prefix)/etc/nginx-ui/.install_secret` |
| Docker | `docker exec <容器名> cat /etc/nginx-ui/.install_secret`，或挂载到 `/etc/nginx-ui` 的目录 |
| Winget 和可执行文件 | Nginx UI 所用 `app.ini` 所在的目录 |

Nginx UI 也会把密钥写入日志，例如可以用 `docker logs <容器名>` 查看。

密钥在启动后 10 分钟内有效。超时后安装向导会被锁定，重启 Nginx UI 即可获得新的密钥。

## 完成安装向导 {#finish-the-install-wizard}

1. 在浏览器中打开 `http://<your_server_ip>:<port>`。端口为 `9000`，使用 Docker 时为您映射的端口。
2. 输入 **安装密钥**，点击 **验证密钥**。
3. 查看 **系统检查**。对于红色的项目，点击旁边的 **尝试修复**。如果没有该按钮，请参阅[故障排查](./troubleshooting#self-check)。黄色的项目不影响安装。
4. 点击 **下一步**。
5. 在 **新安装** 中填写邮箱、用户名和密码。邮箱用于在证书颁发机构注册。如需将已有实例迁移到这台服务器，请改用 **从备份还原**。
6. 点击 **安装**，随后会打开登录页。

## 首次登录时的两步验证 {#two-factor-authentication-on-the-first-sign-in}

安装向导默认开启 **对所有用户强制启用 MFA**。首次登录时，请绑定验证器应用，并把恢复代码保存在 Nginx UI 以外的地方。

如需跳过，可以在向导中关闭该开关，或在首次启动前设置 `NGINX_UI_AUTH_MFA_REQUIRED=false`。参见 [MFA 策略与恢复](./mfa#new-installations)。

## 后续步骤 {#next-steps}

- [创建第一个站点](./first-site)并配置证书。
- [为 Nginx UI 配置 HTTPS](./nginx-proxy-example)，并限制可以访问它的人。
- [备份](./backup-restore)配置。
- [添加用户](./users)或[连接更多服务器](./nodes-and-namespaces)。
