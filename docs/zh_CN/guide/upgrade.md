# 升级 Nginx UI

可以在 Web 界面中升级，也可以使用安装 Nginx UI 时所用的工具升级。如果从 v2 升级，请先阅读[升级到 v3](./upgrade-v3)。

## 升级之前 {#before-you-upgrade}

1. 阅读发行说明。**升级** 页面会在版本下方显示它。
2. [创建备份](./backup-restore#create-a-backup)，并保存安全令牌。
3. 停止 Nginx UI，再复制一份存放 `app.ini` 和数据库的目录。[退回旧版本](#roll-back)时需要它。

   | 安装方式 | 目录 |
   | --- | --- |
   | Docker | 挂载到 `/etc/nginx-ui` 的卷 |
   | Linux 安装脚本 | `/usr/local/etc/nginx-ui`，OpenWrt 上为 `/etc/nginx-ui` |
   | 其他 | `app.ini` 所在目录 |

4. 使用集群时，请安排升级所有节点。版本不同的节点无法[切换](./nodes-and-namespaces#switch-to-a-node)。

::: warning
官方 Docker 镜像在同一个容器中运行 Nginx 和 Nginx UI，替换容器期间站点无法访问。使用其他方式时只会重启 Nginx UI，站点不受影响。
:::

## 选择升级方式 {#choose-a-method}

| 安装方式 | 升级方式 |
| --- | --- |
| Linux 安装脚本 | [Web 界面](#upgrade-in-the-web-interface)或[脚本](#linux-install-script) |
| Docker，已挂载 Docker socket | [Web 界面](#upgrade-in-the-web-interface)或[新镜像](#docker) |
| Docker，未挂载 socket | 只能使用[新镜像](#docker) |
| Kubernetes | [Helm](#other-installations) |
| Homebrew、WinGet、OpenWrt 软件包 | [包管理器](#other-installations) |

## 在 Web 界面中升级 {#upgrade-in-the-web-interface}

需要管理员账号，并且服务器能直接或通过 [GithubProxy](./config-http#githubproxy) 访问 GitHub。

1. 打开 **系统** > **升级**。选中其他节点时不显示此页面，请先切换回 **本地**。
2. 选择 **通道**。
3. 点击 **升级**。已是最新版本时，按钮显示为 **重新安装**；在开发通道上显示为 **安装**。
4. 如果账号启用了两步验证，请完成验证。
5. 等待页面以新版本重新加载。

具体过程取决于安装方式：

- **可执行文件。** Nginx UI 下载发行版，检查签名和摘要，替换自己的可执行文件并重启。运行 Nginx UI 的用户必须能写入该文件所在的目录。
- **Docker，已挂载 socket。** Nginx UI 拉取带有新版本标签的 `uozi/nginx-ui` 镜像，停止容器，再以相同的名称、卷、网络和其他选项启动新容器。如果新容器无法启动，会重新启动旧容器。

::: warning 未挂载 socket 的 Docker
如果容器中没有 `/var/run/docker.sock`，或设置了 `NGINX_UI_IGNORE_DOCKER_SOCKET=true`，Web 界面只会替换容器内的程序，重新创建容器后改动就会丢失。请改为拉取新镜像。
:::

## 发布通道 {#release-channels}

| 通道 | 获得的版本 |
| --- | --- |
| **稳定** | 最新正式版，生产环境请使用它 |
| **预发布** | 最新预发布版；如果正式版更新，则为正式版 |
| **开发版** | 开发分支的最新构建，可能不稳定 |

Nginx UI 会记住上次升级使用的通道，参阅 [UpgradeChannel](./config-node#upgradechannel)。

## 升级多个节点 {#upgrade-several-nodes}

1. 先升级主节点。
2. 打开 **节点**，勾选节点。
3. 点击 **升级**，选择通道，然后点击 **执行**。

节点会逐个升级。如果某个节点失败，日志会显示原因，并继续升级下一个。每个节点按自己的安装方式升级，因此上面关于 Docker 的说明同样适用。

## Docker

使用 Docker Compose：

```shell
docker compose pull nginx-ui
docker compose up -d nginx-ui
```

使用 `docker run` 时，拉取镜像，删除容器，再用相同的选项重新启动：

```shell
docker pull uozi/nginx-ui:latest
docker stop nginx-ui
docker rm nginx-ui
docker run -dit --name=nginx-ui ... uozi/nginx-ui:latest
```

数据保存在 `/etc/nginx` 和 `/etc/nginx-ui` 的卷中。删除容器之前，请确认两者都已挂载。

如果使用 Compose，并且之前在 Web 界面中升级过，请在下次执行 `docker compose up` 之前先拉取镜像。Web 界面按版本号拉取镜像，本地的 `latest` 可能更旧。

## Linux 安装脚本 {#linux-install-script}

再次执行安装命令即可。它会替换程序，并保留您的配置：

```shell
bash -c "$(curl -L https://cloud.nginxui.com/install.sh)" @ install
```

要使用其他通道或已下载的文件，参阅[安装脚本](./install-script-linux)。

## 其他安装方式 {#other-installations}

| 安装方式 | 命令 |
| --- | --- |
| [Homebrew](./install-homebrew) | `brew upgrade nginx-ui`，然后 `brew services restart nginx-ui` |
| [WinGet](./install-winget) | `winget upgrade nginx-ui` |
| [OpenWrt](./install-openwrt) | `apk update`，然后 `apk upgrade nginx-ui` |
| [Kubernetes](./install-kubernetes) | `helm repo update nginx-ui`，然后 `helm upgrade nginx-ui nginx-ui/nginx-ui --namespace nginx-ui --reuse-values` |

## 插件的旧消息 {#old-messages-of-plugins}

在此更改之前，插件返回的错误消息可能包含其配置中的密钥。升级后首次启动时，Nginx UI 会从已存储的消息中移除插件返回的文本，包括备份、证书、DDNS、黑名单、服务发现、Ingress 和插件的最近错误，以及签发日志、部署历史和通知。状态和时间会保留，Nginx UI 自身的消息也会保留，但同一条消息中位于插件文本之后的内容会一并移除。如果恢复旧版本的备份，下次启动时也会清理其中的消息。

有些消息无法判断来源，例如插件自行发送的通知，或者已重命名、已删除或不再使用该插件的站点的告警。对于这些消息，Nginx UI 只会查找当前配置中看起来像密钥的值，旧的密钥可能仍会保留。如果无法单独移除密钥，则移除整条消息。对于目前由插件检查的站点，旧告警中的失败原因会全部移除，包括内置检查给出的原因。

以下副本无法由 Nginx UI 清理：

- 磁盘上的日志文件
- 已发送到其他服务的通知
- 已有的备份
- 与助手的对话

如果在其中发现密钥，请先在所属的服务中更换，再在 Nginx UI 中填写新的密钥。

## 服务令牌的备份 {#backups-of-service-tokens}

用服务令牌创建的备份现在不包含本安装的凭据，例如节点密钥和 `[crypto]` 中的 `Secret`。恢复时保留当前值。参阅[服务令牌创建的备份](./config-backup#backups-made-with-a-service-token)。

- 如果你的自动化用令牌备份，请另外妥善保存一份 `[crypto]` 分区。没有它，已保存的凭据无法带到新服务器。
- 升级前已有的备份任务保持不变。如果某个任务是服务令牌创建的，请编辑它并开启 **省略凭据**。
- 已有的备份不会改变，仍然包含这些凭据，请继续限制对它们的访问。
- 在集群中请升级所有节点，先升级接收请求的节点。服务令牌无法在较旧的节点上创建或更改备份任务。

## 数据文件权限与服务令牌配置访问 {#data-file-permissions-and-service-token-configuration-access}

Nginx UI 现在将其自身的数据文件限制为仅运行服务的用户可读，并将其与服务令牌的配置操作隔离。

- 在 Linux 和 macOS 上，新建的数据库（`database.db`、`inspect.db` 及其 WAL/SHM/journal 辅助文件）、本地备份、密钥文件和 `app.ini` 均以仅所有者可读写的权限（`0600`）创建，已有文件会在启动时自动收紧权限。如果某些文件无法修改权限（例如只读挂载或归属其他用户），Nginx UI 会记录警告并继续启动。
- 服务令牌（`api:read`、`api:write`、`mcp:read`、`mcp:write`）无法再通过配置接口、MCP 或 Nginx 日志查看接口读取 Nginx UI 的数据文件及放置在 Nginx 配置目录中的副本，也无法保存或启用通过 `root` 或 `alias` 指令指向 Nginx UI 数据目录的配置（在数据目录之外具有固定目录前缀且仅使用 `$host` 等内置主机/服务器变量的写法仍然允许）。交互式管理员不受影响。
- 在集群中请先升级所有节点，再使用服务令牌在远程节点上保存或启用 Nginx 配置，或实时查看远程节点的 Nginx 日志流。

## 退回旧版本 {#roll-back}

新版本可能会更改数据库，而且无法转换回去。因此退回旧版本时，需要同时使用升级前复制的数据。

1. 停止 Nginx UI。
2. 用您的副本替换 `app.ini` 所在的目录。升级后在 Nginx UI 中做的改动会丢失。
3. 安装旧版本：
   - **Docker**：把镜像改为旧版本，例如 `uozi/nginx-ui:v3.4.0`，然后重新创建容器。
   - **Linux 安装脚本**：从 [GitHub 发布页面](https://github.com/0xJacky/nginx-ui/releases)下载与您的架构对应的旧版本压缩包，然后执行

     ```shell
     bash -c "$(curl -L https://cloud.nginxui.com/install.sh)" @ install --local ./nginx-ui-linux-64.tar.gz
     ```

4. 启动 Nginx UI，在 **系统** > **关于** 中检查版本。

::: warning
不支持用户角色的旧版本会把所有用户都当作管理员。退回到这类版本之前，请先禁用[只读用户](./user-roles#things-to-know)。
:::

## 故障排查 {#troubleshooting}

| 提示 | 处理方法 |
| --- | --- |
| update already in progress | 等待正在进行的升级结束 |
| permission denied | 运行 Nginx UI 的用户无法写入程序目录。请用安装脚本或包管理器升级 |
| release signature is missing 或 invalid | 下载不完整，或内容在途中被更改。检查 GithubProxy，然后重试 |
| upgrader core platform is unsupported | 没有适用于该系统的构建。请使用其他安装方式 |
| 无法验证升级 | 新版本在 5 分钟内没有响应。检查服务或容器及其日志 |
| failed to pull image | Docker 宿主机无法访问镜像仓库。请手动拉取镜像 |

## 相关内容 {#related}

- [升级到 v3](./upgrade-v3)
- [备份与恢复](./backup-restore)
- [节点与命名空间](./nodes-and-namespaces)
