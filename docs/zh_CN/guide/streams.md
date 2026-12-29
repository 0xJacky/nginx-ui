# Stream

Stream 用于转发 TCP 或 UDP 连接，例如转发到数据库、邮件服务器或 DNS 服务器。Nginx 直接传递流量，不解析 HTTP。网站和 HTTP API 请使用[站点](./sites)。

修改 Stream 需要管理员权限，[只读用户](./user-roles)可以查看列表和编辑器。

## 准备工作 {#before-you-begin}

- Nginx 需要包含 stream 模块。
- `nginx.conf` 中需要有引用 `streams-enabled` 的 `stream` 块：

  ```nginx
  stream {
      include /etc/nginx/streams-enabled/*;
  }
  ```

  **系统** > **自我检查** 会检查这一项，**尝试修复** 可以自动添加。
- 端口必须未被占用，并在防火墙中放行。如果 Nginx 运行在容器中，还需要发布该端口。

## 添加 Stream {#add-a-stream}

1. 打开 **管理 Stream**，点击 **添加**。
2. 输入名称，例如 `postgres.conf`，然后点击 **确定**。新的 Stream 处于禁用状态，只有一个空的服务器。
3. 点击该 Stream 的 **编辑**。
4. 在 **Server** 中点击 **在下面添加指令**，添加 `listen` 和端口，例如 `5432`。
5. 添加 `proxy_pass` 和目标，例如 `192.0.2.10:5432`。
6. 点击 **保存**。
7. 在右侧的 **基本** 标签页中打开 **启用** 并确认。

Nginx UI 会测试配置并重载 Nginx。如果测试失败，Stream 保持禁用，并显示错误。

结果如下：

```nginx
server {
    listen 5432;
    proxy_pass 192.0.2.10:5432;
}
```

对于 UDP，请在 `listen` 中加上 `udp`：

```nginx
server {
    listen 53 udp;
    proxy_pass 192.0.2.53:53;
}
```

## 在多台服务器之间分配连接 {#balance-connections-across-servers}

```mermaid
flowchart LR
  accTitle: 带有备用服务器的 Stream
  accDescr: 客户端连接 Nginx 的 TCP 5432 端口，Nginx 把连接转发到 192.0.2.10:5432。192.0.2.11 是备用服务器，只在前者不可用时使用。
  C["客户端"] -->|"TCP :5432"| N["Nginx"]
  subgraph G["upstream postgres"]
    A["192.0.2.10:5432"]
    B["192.0.2.11:5432"]
  end
  N --> A
  N -.->|"备用"| B
```

1. 在 **基本模式** 下打开 Stream，展开 **Upstream**。
2. 点击 **添加上游**，输入名称，例如 `postgres`。
3. 为每个目标添加一条 `server` 指令。
4. 在 server 标签页中，把 `proxy_pass` 设为上游的名称。
5. 点击 **保存**。

```nginx
upstream postgres {
    server 192.0.2.10:5432;
    server 192.0.2.11:5432 backup;
}
server {
    listen 5432;
    proxy_pass postgres;
}
```

`server` 旁边的开关可以让它暂时退出上游，而不必删除。共享的 [Upstream 分组](./upstreams)仅适用于站点。

## 编辑 Stream {#edit-a-stream}

编辑器右上角的开关用于切换 **基本模式**（表单）和 **高级模式**（以文本编辑整个文件）。切换回 **基本模式** 之前请先保存，因为切换时会重新读取已保存的文件。

保存已启用的 Stream 时，Nginx UI 会写入文件，测试整个 Nginx 配置并重载 Nginx。如果测试或重载失败，会恢复原来的文件。已禁用的 Stream 只写入文件，启用时才测试。

::: warning 注意
保存失败后，错误提示旁边可能同时出现 **保存成功**。请以错误提示为准：修改没有保存。在 **高级模式** 下，编辑器还会重新读取已保存的文件，您的修改会丢失，因此改动较大时请在保存前先复制文本。
:::

部分指令需要额外确认，参见[受限指令](./configs#restricted-directives)。

## 限制可以连接的地址 {#limit-who-can-connect}

在 server 标签页的 **访问控制** 中选择[访问列表](./access-lists)。要为多个 Stream 设置，请在列表中选中它们，然后点击 **访问**。密码保护是 HTTP 功能，不适用于 Stream。

## 禁用、复制、重命名或删除 Stream {#disable-duplicate-rename-or-delete-a-stream}

| 操作 | 位置 | 作用 |
| --- | --- | --- |
| 禁用 | **状态** 列中的开关，或编辑器的 **基本** 标签页 | 从 `streams-enabled` 中移除并重载 Nginx |
| **复制** | 列表 | 以新名称复制文件。副本处于禁用状态，启用前请修改端口 |
| **重命名** | 编辑器的 **基本** 标签页 | 重命名文件，并保留历史记录。即使随后的配置测试失败，新名称也会保留 |
| **删除** | 列表 | 删除文件。请先禁用 Stream，否则 Nginx UI 会拒绝 |

Stream 没有维护模式。

## 恢复较早的版本 {#restore-an-earlier-version}

1. 将编辑器切换到 **高级模式**。
2. 点击 **历史**，选择一个版本并点击 **与当前的比较**。
3. 点击 **恢复此版本**。
4. 点击 **保存**。

## 将 Stream 部署到其他节点 {#deploy-a-stream-to-other-nodes}

在 **基本** 标签页中选择 **命名空间**，或者在 **同步** 下选择节点，也可以两者都选，然后保存。之后的修改会在这些节点上重复执行，Stream 使用的访问列表、片段和证书会一并发送。参见[同步到其他节点的站点和 Stream](./manage-multi-host-nginx-with-cluster#sites-and-streams-synced-to-other-nodes)。

Stream 可以改到另一个命名空间，但加入命名空间后无法再改回不属于任何命名空间。

## 故障排查 {#troubleshooting}

| 问题 | 原因和解决方法 |
| --- | --- |
| 启用失败，提示 `unknown directive "stream"` | Nginx 没有 stream 模块。请安装发行版提供的模块包，或在 `nginx.conf` 中加载动态模块。 |
| Stream 已启用但没有响应 | `nginx.conf` 没有引用 `streams-enabled`。请打开 **系统** > **自我检查**。 |
| 同上，且 Nginx 错误日志中出现 `Address already in use` | 端口被其他程序占用，配置测试无法发现这种情况。请停止该程序，或者换一个端口。 |

## 相关内容 {#related}

- [站点](./sites)
- [配置文件](./configs)
- [访问列表](./access-lists)
- [节点和命名空间](./nodes-and-namespaces)
