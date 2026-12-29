# MCP Nginx 服務管理

## 簡介

這些工具讓 AI 代理和自動化工具查詢 Nginx 的狀態、重新載入設定和重新啟動 Nginx。它們都沒有參數。

## 功能列表

| 工具 | 權限範圍 | 用途 |
|---|---|---|
| `nginx_status` | `mcp:read` | Nginx 是否正在執行，以及上一個命令的結果 |
| `reload_nginx` | `mcp:write` | 載入修改後的設定，不中斷連線 |
| `restart_nginx` | `mcp:write` | 停止並啟動 Nginx |

### 取得 Nginx 狀態

`nginx_status` 傳回 `running`，以及 Nginx UI 上一次執行的 Nginx 命令的輸出（`message`）和 `level`：

```json
{
  "running": true,
  "message": "",
  "level": -1
}
```

如果上一個命令失敗（例如重新載入遭拒），工具會以錯誤的形式傳回它的輸出。

### 重新載入 Nginx

`reload_nginx` 讓設定變更生效。如果 Nginx 沒有執行，則會啟動它。

[設定檔案工具](./mcp-config)會自行重新載入 Nginx，因此在它們之後通常不需要再呼叫此工具。

### 重新啟動 Nginx 服務

`restart_nginx` 重新啟動 Nginx。修改設定後請優先使用 `reload_nginx`。

::: warning 注意
重新啟動會中斷現有連線。
:::
