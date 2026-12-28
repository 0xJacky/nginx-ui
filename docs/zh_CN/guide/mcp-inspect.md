# MCP 流量检测

流量检测工具让 AI 代理能够分析[流量检测](./config-inspect)（菜单中的 **流量情报**）记录的流量：站点提供了哪些内容、谁在攻击它、哪些
请求失败或缓慢，以及应当封锁哪些客户端。只有在检测运行期间，且站点或 Stream 已开启检测时，才会有数据。

## 工具

| 工具 | 权限范围 | 作用 |
|---|---|---|
| `inspect_status` | `mcp:read` | 检测是否正在运行、接收和丢弃的数量、数据库大小、模式，以及哪些站点和 Stream 已开启检测。 |
| `inspect_overview` | `mcp:read` | 汇总筛选出的流量：请求数、状态码类别、字节数、延迟百分位和检测结果。`series: true` 会附加随时间变化的流量。 |
| `inspect_top` | `mcp:read` | 某个 `dimension`（如 `client`、`host`、`country` 或 `rule`）中排名最前的值，通过 `by` 指定按请求数或字节数排序。`path` 和 `user_agent` 需要 `mcp:write`。 |
| `inspect_events` | `mcp:write` | 已保存的请求和 Stream 会话，默认从新到旧，也可以按 `duration_ms` 或 `bytes_received` 等列排序。 |
| `inspect_event` | `mcp:write` | 单个已保存的请求，包含请求头、请求体（如已记录）、TLS、上游尝试和检测结果。 |
| `inspect_findings` | `mcp:write` | 检测结果：规则、客户端、字段和摘录，以及所属的请求。 |
| `inspect_clients` | `mcp:read` | 风险分数最高的客户端，或某个 `address` 的档案。 |
| `inspect_blocks` | `mcp:read` | 当前的封锁、例外，以及将封锁提供给 Nginx 的封锁列表来源。 |
| `inspect_block_add` | `mcp:write` | 封锁地址、网段或国家，可通过 `minutes` 指定时长。 |
| `inspect_block_remove` | `mcp:write` | 按 `id` 解除封锁。 |
| `inspect_exception_add` | `mcp:write` | 永不封锁某个地址或网段，其中已有的封锁会被移除。 |
| `inspect_exception_remove` | `mcp:write` | 按 `id` 移除例外。 |

返回单个请求和检测结果的工具需要 `mcp:write`，与对应 REST 路由需要 `api:write` 一致，因为请求中包含路径、User-Agent 和其他个人数据。
只读用户及其创建的令牌无法调用这些工具。出于同样的原因，在所有工具中使用 `path` 和 `user_agent` 维度，或使用 `path`、`path_like` 和
`user_agent` 筛选条件（包括写在 `where` 中的），都需要 `mcp:write`。其他总量、趋势和排行仍可通过 `mcp:read` 查看。

## 筛选条件

读取流量的工具使用相同的参数，与流量情报页面的筛选条件一致。工具返回的任何值（如主机名、客户端或规则）都可以用来缩小下一次
调用的范围。

| 参数 | 说明 |
|---|---|
| `since` | 向前查询的时长，例如 `15m`、`6h` 或 `7d`。默认为最近一小时。 |
| `from`、`to` | 时间范围，RFC 3339 格式或 Unix 秒。`from` 优先于 `since`。 |
| `kind` | `http` 或 `stream`。 |
| `host`、`client`、`country`、`method`、`path`、`upstream`、`sni`、`tls_protocol`、`user_agent`、`server_port` | 精确匹配。 |
| `path_like` | 路径中包含的文本。 |
| `status` | 具体状态码（如 `404`）或类别（如 `5xx`）。 |
| `rule`、`category`、`min_severity`、`flagged` | 按检测结果筛选。 |
| `min_duration_ms`、`min_bytes_received` | 缓慢的请求、较大的请求。 |
| `where` | JSON 格式的条件组，用于表达单个字段无法表达的条件。 |

列表每次最多返回 200 行；下一页从 `next`（对应 `before`）或 `next_offset`（对应 `offset`）继续。

## 由代理执行封锁

自动封锁客户端的 `enforce` 模式是[实验性功能](./config-inspect#mode)：`inspect_blocks` 返回的这类封锁，其来源（origin）为 `auto`；如果误封了普通访客，
可以用 `inspect_block_remove` 解除。

在 **inspect** 类型的封锁列表来源应用到站点之前，封锁不会拦截任何请求。`inspect_blocks` 会返回这些来源；如果列表为空，则封锁只会被记录。

写入工具与界面采用相同的保护措施：包含回环地址或 MCP 客户端自身地址的网段会被拒绝，MCP 客户端所在的国家以及例外范围内的目标同样会被
拒绝。每条封锁都会记录创建它的令牌或用户。在演示环境中，这些工具不可用。

## 示例

```json
{
  "tool": "inspect_top",
  "parameters": { "dimension": "client", "since": "24h", "status": "4xx" }
}
```

```json
{
  "tool": "inspect_block_add",
  "parameters": { "cidr": "203.0.113.7", "reason": "SQL injection probes", "minutes": 1440 }
}
```
