# MCP 流量檢測

流量檢測工具讓 AI 代理能夠分析[流量檢測](./config-inspect)（選單中的 **流量情報**）記錄的流量：站點提供了哪些內容、誰在攻擊它、哪些
請求失敗或緩慢，以及應當封鎖哪些用戶端。只有在檢測執行期間，且站點或 Stream 已開啟檢測時，才會有資料。

## 工具

| 工具 | 權限範圍 | 作用 |
|---|---|---|
| `inspect_status` | `mcp:read` | 檢測是否正在執行、接收和丟棄的數量、資料庫大小、模式，以及哪些站點和 Stream 已開啟檢測。 |
| `inspect_overview` | `mcp:read` | 彙總篩選出的流量：請求數、狀態碼類別、位元組數、延遲百分位和檢測結果。`series: true` 會附加隨時間變化的流量。 |
| `inspect_top` | `mcp:read` | 某個 `dimension`（如 `client`、`host`、`country` 或 `rule`）中排名最前的值，透過 `by` 指定按請求數或位元組數排序。`path` 和 `user_agent` 需要 `mcp:write`。 |
| `inspect_events` | `mcp:write` | 已保存的請求和 Stream 工作階段，預設從新到舊，也可以按 `duration_ms` 或 `bytes_received` 等欄位排序。 |
| `inspect_event` | `mcp:write` | 單一已保存的請求，包含請求標頭、請求本文（如已記錄）、TLS、上游嘗試和檢測結果。 |
| `inspect_findings` | `mcp:write` | 檢測結果：規則、用戶端、欄位和摘錄，以及所屬的請求。 |
| `inspect_clients` | `mcp:read` | 風險分數最高的用戶端，或某個 `address` 的檔案。 |
| `inspect_blocks` | `mcp:read` | 目前的封鎖、例外，以及將封鎖提供給 Nginx 的封鎖清單來源。 |
| `inspect_block_add` | `mcp:write` | 封鎖位址、網段或國家，可透過 `minutes` 指定時長。 |
| `inspect_block_remove` | `mcp:write` | 按 `id` 解除封鎖。 |
| `inspect_exception_add` | `mcp:write` | 永不封鎖某個位址或網段，其中已有的封鎖會被移除。 |
| `inspect_exception_remove` | `mcp:write` | 按 `id` 移除例外。 |

回傳單一請求和檢測結果的工具需要 `mcp:write`，與對應 REST 路由需要 `api:write` 一致，因為請求中包含路徑、User-Agent 和其他個人資料。
唯讀使用者及其建立的權杖無法呼叫這些工具。出於同樣的原因，在所有工具中使用 `path` 和 `user_agent` 維度，或使用 `path`、`path_like` 和
`user_agent` 篩選條件（包括寫在 `where` 中的），都需要 `mcp:write`。其他總量、趨勢和排行仍可透過 `mcp:read` 檢視。

## 篩選條件

讀取流量的工具使用相同的參數，與流量情報頁面的篩選條件一致。工具回傳的任何值（如主機名稱、用戶端或規則）都可以用來縮小下一次
呼叫的範圍。

| 參數 | 說明 |
|---|---|
| `since` | 向前查詢的時長，例如 `15m`、`6h` 或 `7d`。預設為最近一小時。 |
| `from`、`to` | 時間範圍，RFC 3339 格式或 Unix 秒。`from` 優先於 `since`。 |
| `kind` | `http` 或 `stream`。 |
| `host`、`client`、`country`、`method`、`path`、`upstream`、`sni`、`tls_protocol`、`user_agent`、`server_port` | 精確比對。 |
| `path_like` | 路徑中包含的文字。 |
| `status` | 具體狀態碼（如 `404`）或類別（如 `5xx`）。 |
| `rule`、`category`、`min_severity`、`flagged` | 按檢測結果篩選。 |
| `min_duration_ms`、`min_bytes_received` | 緩慢的請求、較大的請求。 |
| `where` | JSON 格式的條件組，用於表達單一欄位無法表達的條件。 |

清單每次最多回傳 200 列；下一頁從 `next`（對應 `before`）或 `next_offset`（對應 `offset`）繼續。

## 由代理執行封鎖

自動封鎖用戶端的 `enforce` 模式是[實驗性功能](./config-inspect#mode)：`inspect_blocks` 回傳的這類封鎖，其來源（origin）為 `auto`；如果誤封了一般訪客，
可以用 `inspect_block_remove` 解除。

在 **inspect** 類型的封鎖清單來源套用到站點之前，封鎖不會攔截任何請求。`inspect_blocks` 會回傳這些來源；如果清單為空，則封鎖只會被記錄。

寫入工具與介面採用相同的保護措施：包含迴路位址或 MCP 用戶端自身位址的網段會被拒絕，MCP 用戶端所在的國家以及例外範圍內的目標同樣會被
拒絕。每條封鎖都會記錄建立它的權杖或使用者。在示範環境中，這些工具無法使用。

## 範例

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
