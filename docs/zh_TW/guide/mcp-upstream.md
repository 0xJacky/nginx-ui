# MCP 上游狀態

`upstream_status` 顯示 Nginx 代理到的伺服器，以及它們的 `host:port` 是否有回應。AI 代理可以用它找出網站回傳 `502` 或
`504` 的原因。它是唯讀工具，需要 `mcp:read` 權限範圍。

它涵蓋所有 `upstream` 區塊（無論定義在哪裡），以及網站和 Stream 直接代理到的位址。它從不檢查 Nginx 設定中沒有使用的位址，
因此無法用來掃描您的網路。

## 參數 {#parameters}

| 參數 | 說明 |
|---|---|
| `filter` | 只顯示名稱、位址或設定檔包含此文字的上游和位址。 |
| `refresh` | `true` 表示立即檢查每台伺服器。如果有伺服器沒有回應，需要幾秒鐘。否則傳回最近一次定期檢查的結果。 |

## 範例 {#example}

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

- `upstreams` 是各個 `upstream` 區塊，`direct` 是不經過 `upstream` 區塊直接代理到的位址。
- `state` 是設定中的狀態：`on`、`drain` 或 `down`。
- `health` 是檢查的結果：`online`、`offline`；檢查本身無法執行時為 `check_failed`；伺服器尚未檢查時為 `unknown`。在
  **上游** > **上游套接字** 中關閉了某台伺服器的檢查，或 `check_enabled` 為 `false` 時，不會檢查該伺服器。

`online` 表示連接埠接受連線，或為該伺服器設定的外掛檢查已通過，並不表示它背後的應用程式運作正常。參見
[檢查伺服器的健康狀態](./upstreams#check-the-health-of-servers)。
