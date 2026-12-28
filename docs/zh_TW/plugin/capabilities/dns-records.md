---
outline: [2, 3]
---

# DNS 記錄管理

`dns.records` 能力讓外掛可以在 DNS 網域和網站編輯器中列出、建立、更新和刪除一般的 DNS 記錄。它與 [`dns01`](./dns01.md) 相互獨立：只實作記錄管理並不會提供 ACME DNS-01 驗證。

::: warning 需要 Nginx UI v3.5.0
Nginx UI v3.4.0 及更早版本不認識這個能力，會以 `unknown capability "dns.records"` 拒絕整個外掛。請把 [`min_nginx_ui_version`](../versioning.md#the-minimum-nginx-ui-version) 設為 `3.5.0`，寫明外掛需要的版本。
:::

## 宣告服務商 {#declaring-a-provider}

```json [plugin.json]
"min_nginx_ui_version": "3.5.0",
"capabilities": ["dns.records"],
"permissions": ["network"],
"dns_records": {
  "providers": [{
    "name": "MyDNS",
    "code": "mydns",
    "links": { "api": "https://mydns.example/docs/api" },
    "form": {
      "fields": [{
        "key": "MYDNS_API_TOKEN",
        "label": "API token",
        "group": "credential",
        "secret": true
      }]
    }
  }]
}
```

服務商 `code` 和認證表單遵循 [DNS-01 的服務商規則](./dns01.md#declaring-providers)。同一個外掛為兩種能力宣告同一個 `code` 時，兩處宣告必須使用相同的表單。服務商名稱和表單標籤透過 [`content.locales`](./content.md#translations) 翻譯。

對於每個 `dns01` 服務商 `code`，由 ID 按字典順序最小的已啟用外掛提供；例外是 `com.nginxui.dns01`，它始終擁有自己的 `dns01` `code`。如果擁有某個 `code` 的已啟用 `dns01` 外掛也為它宣告了 `dns.records`，那麼該 `code` 的 DNS 記錄同樣歸這個外掛，即使另一個 ID 更小的外掛也為同一個 `code` 宣告了 `dns.records`。如果該 `dns01` 外掛沒有為這個 `code` 宣告 `dns.records`，其他外掛都不能用這個 `code` 管理記錄；只管理記錄的外掛必須選用別的 `code`。官方 DNS-01 外掛擁有其 200 多個服務商 `code`。沒有已啟用的 `dns01` 外掛擁有某個 `code` 時，由 ID 最小的已啟用 `dns.records` 外掛提供。對於內建 DNS 記錄服務商的 `code`，內建服務商優先於外掛。

認證會記錄它所屬的外掛。如果另一個外掛接管了該 `code`，使用者需要編輯認證並明確確認新的所屬外掛，之後該外掛才能收到已儲存的值。請仔細核對所屬外掛：確認後，該外掛就可以使用這個認證。沒有記錄所屬外掛的認證同樣需要先確認，外掛才能用它管理記錄。把認證改為另一個服務商時，只保留新服務商的表單宣告過的值，參見[更換服務商](./dns01.md#switching-the-provider)。

## 方法 {#methods}

每個請求都包含：服務商 `code`（欄位名稱為 `provider`）、DNS 區域 `domain`，以及 `config`，即包含認證值和設定值的對應。絕不要在日誌或錯誤訊息中包含認證的值。

| 方法 | 其他參數 | 結果 |
| --- | --- | --- |
| `dns.records.list` | 選用的 `type` 和 `name` 篩選條件 | `{ "records": [...] }` |
| `dns.records.create` | `record` | `{ "record": { ... } }` |
| `dns.records.update` | 服務商指派的 `id` 和 `record` | `{ "record": { ... } }` |
| `dns.records.delete` | 服務商指派的 `id` | `{}` |

記錄包含 `type`、`name`、`content` 和 `ttl`，還可以包含 `line`、`priority`、`weight`、`proxied` 和 `comment`。名稱相對於 `domain`；區域頂點使用 `@`，不要使用完整網域名稱（FQDN）。回應中包含服務商指派的 `id`。`line` 是服務商自己的線路代碼；列出可用線路目前還不屬於這個能力。

對於列表的 `name` 篩選條件，以及建立和更新時的記錄名稱，宿主會先把其中的國際化標籤轉換為小寫 ASCII（punycode），再傳送給外掛。外掛應以同樣的形式回傳相對名稱。

列表的 `name` 篩選條件按相對名稱的子字串比對，不區分大小寫。空的篩選條件符合所有名稱。外掛必須取得服務商的每一頁結果；任何一頁取得失敗時，應回傳錯誤，而不是回傳看似成功的部分結果。

建立時，未設定的選用值使用服務商的預設值。更新時，提供的選用值會取代目前的值；未設定的選用值保持目前的值，包括 `line`。明確提供的 `false` 和 `0` 是有意義的值。更新時，`comment` 為空或省略會清除備註。

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "method": "dns.records.create",
  "params": {
    "provider": "mydns",
    "config": { "MYDNS_API_TOKEN": "example-token" },
    "domain": "example.com",
    "record": { "type": "A", "name": "www", "content": "192.0.2.1", "ttl": 300 }
  }
}
```

```json
{
  "jsonrpc": "2.0",
  "id": 1,
  "result": {
    "record": { "id": "record-1", "type": "A", "name": "www", "content": "192.0.2.1", "ttl": 300 }
  }
}
```

服務商操作失敗時，請回傳錯誤，而不是空結果。認證欄位無效時使用 `-32003` 和 `data.field`，其他失敗使用 `-32000`。[plugin-spec](https://github.com/nginxui/plugin-spec) 中的 DNS 記錄 JSON-RPC 範例資料展示了這四個方法和一個設定無效的回應。
