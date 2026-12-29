# 使用集群节点管理多主机 Nginx

::: tip 推荐方式
当您希望通过单个 Nginx UI 控制面板管理多台主机上的 nginx 时，请使用**集群节点**功能，而不是宿主机 SSH 模式。
:::

## 如何选择

| 需求 | host_via_ssh | 集群节点 |
|---|---|---|
| 主机 A 上的容器管理主机 A 上的 nginx | ✓ | ✓（过于复杂） |
| 主机 A 上的容器管理主机 B 上的 nginx | ✗ | ✓ |
| 通过单个 Web 界面查看多台主机的配置/日志 | 否 | ✓ |
| 对等节点不可达时各主机保持自主运行 | 否 | ✓ |

## 推荐拓扑

```mermaid
flowchart TB
  accTitle: 一个主节点，每台主机各运行一个 Nginx UI
  accDescr: 浏览器打开主节点。主节点通过 HTTP 或 HTTPS 把请求转发到各对等节点的 Nginx UI。每个 Nginx UI 只管理本机的 Nginx。
  B["浏览器"] --> L
  subgraph H1["主机 A：主节点"]
    L["Nginx UI"]:::ui --> N1["Nginx"]
  end
  L -->|"HTTP(S)"| P1
  L -->|"HTTP(S)"| P2
  subgraph H2["主机 B：对等节点"]
    P1["Nginx UI"]:::ui --> N2["Nginx"]
  end
  subgraph H3["主机 C：对等节点"]
    P2["Nginx UI"]:::ui --> N3["Nginx"]
  end
```

| 层级 | 作用 | 说明 |
|---|---|---|
| 浏览器 | 打开主节点的 Nginx UI | 日常操作只需要进入一个控制台 |
| 主节点 | 注册对等节点并提供节点切换器 | 也可以管理本机 nginx |
| 对等节点 | 分别运行自己的 Nginx UI 实例 | 每个节点管理同一主机上的 nginx |
| 集群联邦 | 连接主节点与对等节点 | 请求会在当前选中的节点上执行 |

主节点不会通过 SSH 连接到其他主机，而是通过集群节点连接转发操作。如果某个节点以 Docker 方式运行 Nginx UI，并管理同一宿主机上的 nginx，请只在该节点上配置 [在 Docker 中管理宿主机 Nginx](./manage-host-nginx-from-docker)。

## 配置步骤

### 1. 在每台主机上安装 nginx-ui

建议每个节点尽量使用相同的部署方式。原生 Linux 安装可以执行：

```bash
bash -c "$(curl -L https://cloud.nginxui.com/install.sh)" @ install -r https://cloud.nginxui.com/
```

也可以使用 Docker 部署。可参考 [安装脚本](./install-script-linux) 和 [快速开始](./getting-started#install-with-docker) 了解可用的安装方式。

### 2. 复制每个对等节点的节点密钥

登录对等节点的 Web 界面，进入 **偏好设置** > **节点**，复制 **节点密钥**。

### 3. 在主节点上注册对等节点

在 **节点** 页面添加每个对等节点，参阅[添加节点](./nodes-and-namespaces#add-a-node)。对于无人值守部署，可以通过 `app.ini` 或 Docker 环境变量配置：

::: code-group

```ini [app.ini]
[cluster]
Node = http://10.0.0.2:9000?name=host-b&node_secret=<host-b-secret>&enabled=true
Node = http://10.0.0.3:9000?name=host-c&node_secret=<host-c-secret>&enabled=true
```

```yaml [docker-compose.yml]
services:
  nginx-ui:
    environment:
      - NGINX_UI_CLUSTER_NODE=http://10.0.0.2:9000?name=host-b&node_secret=...&enabled=true,http://10.0.0.3:9000?name=host-c&node_secret=...&enabled=true
```

:::

### 4. 在 Web 界面中切换节点

侧边栏顶部的节点切换器会将后续所有操作路由到所选节点。每个操作都**在该节点本地执行**。主机之间不需要 SSH 通信。对等节点的 Nginx UI 版本必须与主节点相同才能选择，参阅[切换到节点](./nodes-and-namespaces#switch-to-a-node)。

## 同步到其他节点的站点和 Stream {#sites-and-streams-synced-to-other-nodes}

要给站点分组、定期复制或一次性全部发送，请使用[命名空间](./nodes-and-namespaces#create-a-namespace)。

保存、删除、重命名、启用或禁用站点或 Stream 时，改动也会发送到它自己的同步节点，以及所属命名空间的同步节点。站点的维护模式同样如此。Nginx UI 会以通知的形式报告每个节点的结果。

- 已禁用的节点会被跳过，且不发送通知。禁用期间的改动之后不会补发，因此启用节点后，请重新保存该站点或 Stream；删除、重命名等其他改动，请在该节点上再执行一次。
- 已禁用的节点仍是同步节点。只要它处于选中状态，节点列表就会显示它，并带有 **禁用** 标签。取消勾选即可移除；要选择已禁用的节点，请先启用它。
- 名称可以包含空格、`+`、`?`、`#`、`%` 和非 ASCII 字符。包含完整转义序列的名称（例如 `a%20b.conf`）不会同步，因为节点会把它读成 `a b.conf`，此时会有通知报告错误。如需同步，请重命名该文件后再保存一次，因为这次重命名本身也不会发送。

## 同步到其他节点的配置文件和证书 {#configuration-files-and-certificates-synced-to-other-nodes}

保存配置文件时，也会把它发送到它的同步节点，以及为其所在目录设置的同步节点。重命名会发送到该文件自己的同步节点，删除会发送到对话框中选择的节点。保存、签发或续期证书时，证书会发送到它自己的同步节点，以及加载该证书的站点和 Stream 的同步节点。Nginx UI 会以通知的形式报告每个节点的结果。

已禁用的节点会被跳过，且不发送通知。禁用期间的改动之后不会补发。它仍会作为同步节点保持选中，并带有 **禁用** 标签。启用节点后：

- 重新保存该配置文件；删除或重命名请在该节点上再执行一次。
- 重新保存或续期该证书，否则节点要到下一次自动续期时才会收到。

## 为对等节点签发 DNS-01 证书

DNS-01 插件只需要安装在主节点上。在节点切换器中选中某个对等节点后，站点编辑器的证书对话框会提供 **DNS 验证**：**在主节点**，这也是默认选项。此时主节点会：

- 使用自己的 DNS 凭证验证域名，凭据不会离开主节点；
- 把证书发送到对等节点，由那里的站点加载；
- 负责续期，并把每次续期后的证书发送到对等节点；如果当时对等节点已禁用则不发送，请在启用后重新续期。

在主节点的证书列表中，这些证书带有 **用于 &lt;节点&gt;** 标签。删除后主节点会停止续期；对等节点上的文件默认保留，也可以选择一并删除，但如果对等节点的配置仍在加载这些文件，则会保留。

选择 **在本节点** 时，使用对等节点自己的插件和 DNS 凭证进行验证。直接登录对等节点时只有这一种方式，缺少插件时对话框会提示安装。对等节点需要运行能够接收此类证书的版本。

## 集群与 host_via_ssh 组合使用

您可以让每个集群对等节点在内部运行 host_via_ssh。在这种布局中，容器只管理本机 nginx，跨主机协调由集群联邦处理。

另请参阅：

- [Cluster 配置参考](./config-cluster)
- [在 Docker 中管理宿主机 Nginx](./manage-host-nginx-from-docker)
