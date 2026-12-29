# MCP 上游状态

`upstream_status` 显示 Nginx 代理到的服务器，以及它们的 `host:port` 是否有响应。AI 代理可以用它查找站点返回 `502` 或
`504` 的原因。它是只读工具，需要 `mcp:read` 权限范围。

它涵盖所有 `upstream` 块（无论定义在哪里），以及站点和 Stream 直接代理到的地址。它从不检查 Nginx 配置中没有使用的地址，
因此无法用来扫描您的网络。

## 参数 {#parameters}

| 参数 | 说明 |
|---|---|
| `filter` | 只显示名称、地址或配置文件包含此文本的上游和地址。 |
| `refresh` | `true` 表示立即检查每台服务器。如果有服务器没有响应，需要几秒钟。否则返回最近一次定期检查的结果。 |

## 示例 {#example}

```json
{
  "tool": "upstream_status",
  "parameters": { "filter": "backend", "refresh": true }
}
```

```json
{
  "check_enabled": true,
  "upstreams": [
    {
      "name": "backend",
      "config_path": "/etc/nginx/conf.d/upstream-backend.conf",
      "servers": [
        { "address": "192.0.2.1:8080", "state": "on", "weight": 2, "health": "online", "latency_ms": 1.4 },
        { "address": "192.0.2.2:8080", "state": "drain", "health": "offline" }
      ]
    }
  ],
  "direct": []
}
```

- `upstreams` 是各个 `upstream` 块，`direct` 是不经过 `upstream` 块直接代理到的地址。
- `state` 是配置中的状态：`on`、`drain` 或 `down`。
- `health` 是检查的结果：`online`、`offline`；检查本身无法运行时为 `check_failed`；服务器尚未检查时为 `unknown`。在
  **上游** > **上游套接字** 中关闭了某台服务器的检查，或 `check_enabled` 为 `false` 时，不会检查该服务器。

`online` 表示端口接受连接，或为该服务器设置的插件检查已通过，并不表示它背后的应用工作正常。参见
[检查服务器的健康状态](./upstreams#check-the-health-of-servers)。
