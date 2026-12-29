# MCP 憑證管理

## 簡介 {#introduction}

這些工具讓 AI 代理與自動化工具可以檢視 Nginx UI 管理的憑證，並透過其 ACME 支援簽發新憑證。任何工具都不會回傳私密金鑰或 DNS 認證的內容。

## 功能列表 {#feature-list}

| 工具 | 權限範圍 | 用途 |
|---|---|---|
| `certificate_list` | `mcp:read` | 列出憑證，可依網域篩選 |
| `certificate_get` | `mcp:read` | 取得一張憑證，並追蹤仍在進行的簽發 |
| `certificate_issue` | `mcp:write` | 簽發憑證並開啟其自動續期 |

## 列出憑證 {#list-certificates}

```json
{
  "tool": "certificate_list",
  "parameters": { "filter_by_domain": "example.com" }
}
```

回應範例：

```json
{
  "certificates": [
    {
      "id": 3,
      "name": "example.com",
      "domains": ["example.com", "www.example.com"],
      "key_type": "EC384",
      "challenge_method": "http01",
      "state": "valid",
      "renewal_method": "http01",
      "auto_renewal": true,
      "issuer": "E7",
      "not_before": "2026-12-01T00:00:00Z",
      "not_after": "2027-03-01T00:00:00Z",
      "days_left": 68,
      "renew_at": "2027-01-30T00:00:00Z",
      "ssl_certificate_path": "/etc/nginx/ssl/example.com_www.example.com_EC384/fullchain.cer",
      "ssl_certificate_key_path": "/etc/nginx/ssl/example.com_www.example.com_EC384/private.key"
    }
  ]
}
```

`state` 的值為 `valid`、`expiring`、`expired`、`failed`、`issuing`、`not_issued`，沒有自動續期的憑證為 `manual`。

## 簽發憑證 {#issue-a-certificate}

| 參數 | 說明 |
|---|---|
| `domains` | 必填。憑證涵蓋的網域或 IP 位址。 |
| `name` | 憑證所屬的網站設定。預設為第一個網域。 |
| `challenge_method` | `http01`（預設）或 `dns01`。萬用字元網域需要 `dns01`。 |
| `dns_credential_id` | `dns01` 使用的 DNS 認證。未提供有效認證時，錯誤訊息會依 ID 與名稱列出已儲存的認證。 |
| `key_type` | `EC256`、`EC384`（預設）、`RSA2048`、`RSA3072` 或 `RSA4096`。 |
| `acme_user_id` | 取代預設帳戶使用的 ACME 帳戶。ID 不存在時會被拒絕，錯誤訊息會依 ID 與名稱列出已儲存的帳戶。 |
| `replace_existing` | 即使已有名稱與金鑰類型相同且可用的憑證，或另一個名稱的憑證以該金鑰類型涵蓋相同的網域、使用相同的檔案，仍重新簽發。 |

```json
{
  "tool": "certificate_issue",
  "parameters": { "domains": ["example.com"], "name": "example.com" }
}
```

呼叫最多等待 20 秒，並以上述格式回傳憑證。如果 CA 需要更長時間，`state` 為 `issuing`，簽發會在背景繼續，用戶端中斷連線後也是如此。以回傳的 `id` 呼叫 `certificate_get` 可讀取結果：`last_error` 說明 `failed` 的簽發為何沒有成功。

```json
{
  "tool": "certificate_get",
  "parameters": { "id": 3 }
}
```

若要重新簽發憑證，請傳入簽發時使用的 `name`。如果為相同的網域（不區分順序與大小寫）指定了其他名稱，呼叫會被拒絕，錯誤訊息會指出既有的憑證。設定 `replace_existing` 後，會將其簽發為第二張憑證，它可能寫入與第一張相同的檔案。

如果簽發因內部錯誤中斷，呼叫會回報錯誤，憑證變為 `failed`。重試前請先用 `certificate_list` 檢查，因為 CA 可能已經計入該訂單。如果 `last_error` 說明憑證已簽發並儲存，則無需重新簽發：自動續期會在大約 12 小時後將其載入 Nginx 並傳送到節點，不會產生新訂單。

新憑證會被儲存，但不會被任何網站使用。請用 `nginx_config_modify` 在網站設定中引用其路徑。

::: warning 速率限制
每次簽發都會向 CA 提交訂單，失敗的也會計入。為避免觸及速率限制，透過 MCP 發起的簽發同一時間只能執行一個。除非設定 `replace_existing`，否則仍然可用的憑證，或以其他名稱涵蓋相同網域的憑證會被保留。
:::
