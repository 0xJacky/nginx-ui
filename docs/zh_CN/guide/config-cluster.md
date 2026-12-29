# 集群

自 v2.0.0-beta.23 起，您可以在配置文件的 `cluster` 分区中定义集群的节点。要在 Web 界面中添加节点，参阅[节点与命名空间](./nodes-and-namespaces#add-a-node)。

## Node
- 类型：`string`，可重复
- 结构：`Scheme://Host(:Port)?name=节点名称&node_secret=节点密钥&enabled=(true/false)`
- 示例：`http://10.0.0.1:9000?name=node1&node_secret=my-node-secret&enabled=true`

`name` 和 `node_secret` 为必填，缺少任意一项的条目会被跳过。没有 `enabled=true` 时，节点会被添加，但处于禁用状态。

请填写节点的最终地址。只有当节点把请求重定向到同一主机、同一路径的 `https` 地址（端口不限）时，Nginx UI 才会跟随；写入请求还要求状态码为 `307` 或 `308`。同步站点、Stream、配置文件或证书时遇到其他重定向会失败，并发送通知。

要配置多个节点，请重复该键：
```ini
[cluster]
Node = http://10.0.0.1:9000?name=node1&node_secret=my-node-secret&enabled=true
Node = http://10.0.0.2:9000?name=node2&node_secret=my-node-secret&enabled=false
Node = http://10.0.0.3?name=node3&node_secret=my-node-secret&enabled=true
```

Nginx UI 会在启动时创建这些节点。如果不想重启就重新读取文件，在 **节点** 页面点击 **从设置中加载**。

为了避免与数据库中已有的节点冲突，Nginx UI 会比较地址，即 `?` 之前的部分。地址不存在时创建节点；已存在时不做任何改动，即使名称、密钥或 `enabled` 不同也是如此。请在 **节点** 页面编辑这样的节点。

如果您从配置文件中删除了某个节点，Nginx UI 不会删除数据库中的记录。
