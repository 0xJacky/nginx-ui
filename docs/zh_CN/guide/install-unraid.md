# 在 Unraid 上安装

官方 Community Applications 模板位于 [`nginxui/unraid`](https://github.com/nginxui/unraid) 仓库，共有两个。该仓库通过 Unraid 的 **Validate** 和 **Scan** 提交检查后，即可在 Community Applications 中搜索到这些模板。

## 独立模板 {#standalone-template}

如果需要 Nginx UI 运行并管理内置的 Nginx，请选择 **Nginx UI**。默认的宿主机路径如下：

| 宿主机路径 | 容器路径 |
| --- | --- |
| `/mnt/user/appdata/nginx-ui` | `/etc/nginx-ui` |
| `/mnt/user/appdata/nginx-ui/nginx` | `/etc/nginx` |
| `/mnt/user/appdata/nginx-ui/www` | `/var/www` |

安装后打开 `http://<unraid-address>:8080`。使用默认映射时，安装密钥保存在 `/mnt/user/appdata/nginx-ui/.install_secret`。请在容器启动后 10 分钟内完成安装。已安装的插件（包括内置的 DNS-01 插件）保存在 `/mnt/user/appdata/nginx-ui/plugins`。

容器镜像的更新由 Unraid 管理，因此该模板不挂载 Docker Socket，并关闭了 Nginx UI 依赖它的自我更新功能。

## SWAG 控制器模板 {#swag-controller-template}

如果 Nginx 由已有的 LinuxServer SWAG 容器运行，请选择 **Nginx UI (SWAG)**。该模板会禁用内置 Nginx，并在端口 `9000` 上提供 Nginx UI。

安装前：

1. 将 **SWAG container name** 设为 Docker 容器的准确名称，默认为 `swag`。
2. 将 **SWAG appdata** 设为与 SWAG 容器相同的宿主机路径，默认为 `/mnt/user/appdata/swag`。
3. 两个容器中的共享目标路径都必须保持为 `/config`。Nginx UI 写入 `/config/nginx`，读取 `/config/log/nginx`，这些路径必须与 SWAG 中一致。

SWAG 模板会挂载 `/var/run/docker.sock`，以便 Nginx UI 测试、重载和重启另一个容器中的 Nginx。能够访问 Docker Socket 等同于拥有宿主机的 root 权限。请限制对 Nginx UI 的访问，保持两步验证开启，切勿将端口 `9000` 直接暴露到互联网。

## PUID 与 PGID {#puid-and-pgid}

Nginx UI 官方镜像不是 LinuxServer 镜像，不使用 `PUID` 和 `PGID`，因此官方模板没有提供这两个变量。添加它们不会改变容器用户，也无法修复 SWAG 的 Nginx 配置问题。

## 相关内容 {#related}

- [完成安装向导](./getting-started#finish-the-install-wizard)
- [容器控制](./config-nginx#container-control)
