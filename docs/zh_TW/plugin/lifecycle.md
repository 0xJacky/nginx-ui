---
outline: [2, 3]
---

# 生命週期

本頁跟隨外掛進程從啟動到結束的整個過程。它適用於帶有 `server` 區塊的外掛，沒有 `server` 區塊的外掛沒有進程。

Nginx UI 用六個方法驅動生命週期，外掛還可以選擇實作第七個：

| 方法 | 類型 | 用途 |
| --- | --- | --- |
| `plugin.initialize` | 請求 | 交握：版本、能力、設定、權限。 |
| `plugin.initialized` | 通知 | 交握成功，外掛可以呼叫宿主 API。 |
| `plugin.configure` | 請求 | 設定已變更。 |
| `plugin.settings.test` | 請求 | 測試候選設定，但不套用。可選，參見[測試設定](#testing-settings)。 |
| `plugin.ping` | 請求 | 健康檢查。 |
| `plugin.shutdown` | 請求 | 完成進行中的工作，準備結束。 |
| `plugin.exit` | 通知 | 立即結束。 |

::: tip 提示
SDK 實作了所有這些方法，你只需提供設定變更和關閉時要做的事。
:::

## 交握 {#handshake}

啟動進程後，Nginx UI 首先傳送 `plugin.initialize`：

```json
{
  "jsonrpc": "2.0", "id": 1, "method": "plugin.initialize",
  "params": {
    "host": { "version": "2.7.0", "os": "linux", "arch": "amd64", "locale": "en" },
    "settings": {},
    "permissions": ["network"]
  }
}
```

- `settings` 是外掛已儲存的設定，首次安裝時為 `{}`。
- `permissions` 是外掛持有的權限。它一律與清單一致，因為 Nginx UI 不會啟動權限尚待核准的外掛。

外掛以它實作的內容回覆：

```json
{ "jsonrpc": "2.0", "id": 1, "result": { "api_version": 1, "capabilities": ["dns01"] } }
```

| 欄位 | 意義 |
| --- | --- |
| `api_version` | 進程的協定世代，必須等於 Nginx UI 實作的世代 `1`。 |
| `capabilities` | 執行中的進程實作的能力。作為集合必須與清單的 `capabilities` 完全一致。 |
| `transports` | 外掛提供的傳輸方式，例如 `["stdio", "grpc"]`。標準輸入輸出總是可用；列出 `grpc` 即啟用 [gRPC 傳輸](./protocol.md#grpc-transport)。 |
| `rpc_socket`、`rpc_pipe`、`rpc_port`、`rpc_token` | gRPC 傳輸的監聽位置，參見[通訊協定](./protocol.md#grpc-transport)。 |
| `http_pipe`、`http_port` | Windows 上的外掛提供 HTTP 介面的位置，參見 [HTTP 介面](./http.md#where-to-listen)。 |

`api_version` 為其他值，或者能力清單與清單檔案有任何差異，交握都會失敗。Nginx UI 最多等待 **10 秒**，因此請把啟動時的工作（載入大型目錄、預熱快取）控制在這個時間內，或者放到交握之後進行。

交握成功後，Nginx UI 傳送 `plugin.initialized`。從這時起外掛才可以呼叫[宿主 API](./host-api.md)，更早的呼叫可能會被拒絕。

## 設定 {#settings}

外掛執行期間，每當使用者儲存外掛的設定，Nginx UI 就會傳送新的設定：

```json
{ "jsonrpc": "2.0", "id": 2, "method": "plugin.configure", "params": { "settings": { "timeout": 90 } } }
```

外掛在後續呼叫使用新值之後回覆 `{}`。交握時的設定不會作為 `plugin.configure` 呼叫重複傳送，不過 Nginx UI 可能在交握後立即傳送一次。`host.settings.get` 可以隨時回傳目前的設定。

### 測試設定 {#testing-settings}

設定表單中從來沒有已儲存的機密：Nginx UI 傳給瀏覽器的只是預留位置內容（參見[設定](./manifest.md#settings)）。因此表單裡的「測試」按鈕無法傳送機密本身。外掛也不應提供這樣的 HTTP 介面：機密退回使用已儲存的值，其餘內容（例如要連線的位址）卻取自請求。這樣的介面會讓呼叫者把已儲存的機密傳往自己指定的位址。

測試改由 Nginx UI 發起。外掛在清單中宣告 `settings_schema.test` 並實作 `plugin.settings.test`，即可啟用：

```json
{
  "jsonrpc": "2.0", "id": 7, "method": "plugin.settings.test",
  "params": { "settings": { "url": "https://api.example.com", "api_key": "the stored key", "timeout": 30 } }
}
```

```json
{ "jsonrpc": "2.0", "id": 7, "result": { "ok": false, "message": "The API answered 401 Unauthorized." } }
```

- `settings` 是完整的：Nginx UI 已用已儲存的機密取代預留位置內容，並用 schema 中的預設值補上缺少的值。這些值只用於本次測試，不要套用、保存，也不要寫入日誌。
- `ok` 表示這些設定是否可用。`message` 是給使用者看的簡短文字，會原樣顯示。
- 要指出某個設定項，就回傳錯誤 `-32003`，並把 `data.field` 設為它的鍵，參見[錯誤](./protocol.md#errors)。Nginx UI 會把它顯示為測試失敗。
- `-32601`（方法不存在）告訴 Nginx UI 該進程無法測試，使用者會看到外掛無法測試自己的設定。

該呼叫透過標準輸入輸出傳遞。Nginx UI 最多等待 `settings_schema.test.timeout_seconds` 秒（未填或為 0 時為 15 秒，最多 60 秒），並且每個外掛同一時間只執行一個測試。

::: danger 切勿回顯機密
`message` 會顯示在瀏覽器中。不要在其中放入認證、請求標頭、請求本文或回應本文，也不要放入帶有認證的 URL。Nginx UI 會從訊息中移除它所知道的機密值（包括原樣形式及其 URL、Base64 和 JSON 形式），去掉控制字元，並截斷到 512 個字元，但它無法辨識機密的一部分或經過其他轉換的機密。請用自己的話說明出了什麼問題，例如「401 Unauthorized」或「connection refused」。
:::

#### 測試可以使用哪些機密 {#which-secrets-a-test-may-use}

測試使用瀏覽器傳送的值。對於瀏覽器保留為預留位置內容的機密，**只有當它綁定的每個設定項都仍是已儲存的值時**，Nginx UI 才會用已儲存的設定補上它。否則測試會被拒絕，並提示使用者重新輸入機密。因此，測試永遠不會把已儲存的機密和設定中尚未儲存的位址放在一起。

機密預設綁定其他所有設定項，除非它的 `bound_to` 列出了決定它傳往何處的設定項：

```json [plugin.json]
{ "key": "api_key", "type": "secret", "display_name": "API key", "bound_to": ["url"] }
```

這樣，使用者修改 `timeout` 後仍可以用已儲存的機密測試，但修改了 `url` 的測試需要重新輸入機密。請列出所有可能改變機密去向的設定項：主機、連接埠、代理，以及決定端點的區域。對測試而言，不填寫 `bound_to` 是安全的預設做法。

設定項的值與已儲存的值不同時，就算作已修改。沒有值時按 schema 的 `default` 計算；`""` 和空清單是獨立的值，只彼此相等，以及與沒有 `default` 的缺失值相等。如果綁定的設定項本身也是機密，只要為它輸入了值就算作已修改，無論輸入的是什麼（只有在沒有儲存值時輸入 `""` 才算未修改）：Nginx UI 從不把輸入的機密與已儲存的機密比較。

#### 儲存會保留哪些機密 {#which-secrets-a-save-keeps}

儲存使用同樣的規則，但只針對機密的 `bound_to` 列出的設定項。以上面的清單為例，如果儲存修改了 `url`，同時為 `api_key` 傳送預留位置內容或省略 `api_key`，儲存會以錯誤 `55034` 被拒絕，錯誤中會指出機密和設定項，並且不儲存任何內容。產生的表單會在機密欄位上顯示這個錯誤，並提示使用者重新輸入機密。對該機密而言，新輸入的機密（或用 `""` 清除機密）一律會被接受；如果有多個已儲存的機密綁定到被修改的設定項，每一個都需要重新輸入。

向節點同步設定的叢集控制端會傳送它已儲存的值，包括機密，因此只有當控制端完全沒有某個綁定機密的值、而節點儲存了它，並且某個綁定的設定項不同時，同步才會被拒絕。請在控制端上輸入該機密，或關閉該外掛的設定同步。

沒有 `bound_to` 的機密在儲存時不受綁定：儲存與以前一樣，任何設定項都可以在保留已儲存機密的同時修改。因此，兩條規則只在不填寫 `bound_to` 時有區別：

| `bound_to` | 使用已儲存機密的測試 | 保留已儲存機密的儲存 |
| --- | --- | --- |
| 不填寫 | 其他任一設定項被修改時拒絕 | 允許 |
| 列出鍵 | 列出的設定項被修改時拒絕 | 列出的設定項被修改時拒絕 |

宣告 `bound_to` 後，儲存時這條路徑也會被堵上。不宣告的話，能儲存設定的人仍然可以透過儲存，把已儲存的機密指向自己選擇的位址，儘管同樣修改的測試會被拒絕。

## 健康檢查 {#health-checks}

進程執行期間，Nginx UI 每 **15 秒**傳送一次 `plugin.ping`，並要求在 **5 秒**內收到 `{}`。連續 **3** 次沒有回應，它就會終止進程，並以當機處理。

::: warning 注意
外掛即使在忙於其他呼叫時也必須回應 ping。請獨立於耗時工作處理 ping，至少也要優先處理它。SDK 會替你做到這一點。
:::

## 停止 {#stopping}

外掛被停用、解除安裝、更新、（`on_demand` 外掛）閒置足夠久，或 Nginx UI 關閉時，Nginx UI 會停止外掛：

1. 傳送 `plugin.shutdown`，最多等待 **5 秒**的回覆。外掛應利用這一步完成進行中的呼叫（包括未結束的 gRPC 呼叫和日誌串流），並拒絕新的呼叫，然後回覆 `{}`。
2. 傳送 `plugin.exit`，無論是否收到了回覆。
3. 最多等待 **5 秒**讓進程結束。
4. 終止進程。

收到 `plugin.exit` 後，外掛應盡快結束，不再等待輸入，並順便關閉 gRPC 和 HTTP 監聽，以狀態碼 `0` 結束。任何其他狀態碼，或者沒有經過這些訊息就結束，都視為當機。

## 當機與重新啟動 {#crashes-and-restarts}

自行結束的 `resident` 進程視為當機。Nginx UI 會在 1、2、4、8 秒後以及之後每 16 秒重新啟動它。5 分鐘內當機 3 次後，它就不再嘗試，並把外掛標記為失敗，直到有人手動重新啟動。

`on_demand` 進程在首次需要時啟動，在 `idle_timeout_seconds` 內沒有呼叫後停止，下一次呼叫會再次啟動它。沒有人等待它時發生的當機不計入限制。

::: warning 注意
進程也可能在任何時刻不經停止流程就被終止，例如超出記憶體限制時。請不要依賴 `plugin.shutdown` 來保持資料目錄中檔案的一致性：先寫入暫存檔再重新命名，或者使用能在當機後復原的資料庫。
:::

## 環境變數 {#environment}

Nginx UI 為進程設定以下變數：

| 變數 | 意義 |
| --- | --- |
| `NGINX_UI_PLUGIN_ID` | 外掛 ID。 |
| `NGINX_UI_PLUGIN_API_VERSION` | Nginx UI 實作的協定世代，例如 `1`。 |
| `NGINX_UI_PLUGIN_DATA_DIR` | 只有本外掛可以寫入的目錄的絕對路徑。所有狀態都儲存在這裡。 |
| `NGINX_UI_VERSION` | Nginx UI 的版本。 |
| `NGINX_UI_DEMO` | Nginx UI 作為公開展示執行時為 `1`，外掛可以用預留位置內容取代展示環境無法提供的資料。否則不設定。 |
| `NGINX_UI_PLUGIN_HTTP_SECRET` | 提供 HTTP 介面的外掛所用的密鑰。參見 [HTTP 介面](./http.md)。 |

### 對外代理 {#outbound-proxy}

當 Nginx UI 設定了對外 HTTP 代理時，持有 `network` 權限的外掛會透過 `HTTP_PROXY`、`HTTPS_PROXY` 和 `NO_PROXY`（及其小寫形式）收到代理設定，大多數語言的標準 HTTP 用戶端不需額外程式碼就會使用它。`NO_PROXY` 總是包含回送位址。這些變數在進程啟動時讀取，因此代理設定變更後，外掛在下次啟動時才會生效。沒有 `network` 權限的外掛永遠不會收到它們。

## 資源限制 {#resource-limits}

在使用 cgroup v2 的 Linux 上，Nginx UI 可以限制外掛進程的記憶體和 CPU 時間。維運人員在 **偏好設定 > 外掛** 中設定限制，外掛的 [`server.resources`](./manifest.md#resources) 提示值可以降低限制，但不能提高限制。每個外掛執行在自己的群組 `<cgroup 根目錄>/nginx-ui/plugins/<外掛 ID>` 中，並停用置換空間。

超出記憶體限制的進程會被立即終止並以當機處理，因此持續超出限制的外掛最終會被標記為失敗。在無法強制執行限制的環境中（其他作業系統、權限不足、未委派 cgroup 的容器），外掛在沒有限制的情況下執行，其詳細資料會說明限制未生效。

## 衝突的外掛 {#conflicting-plugins}

兩個[衝突](./manifest.md#dependencies-and-conflicts)的外掛永遠不會同時執行：

- 衝突的外掛已啟用時，啟用外掛會失敗，錯誤訊息會指出另一個外掛，除非使用者選擇取代它（先停用它）。
- 一步完成安裝和啟用的外掛套件，在衝突的外掛已啟用時保持停用，除非選擇了取代。
- 啟動時，與保持啟用的外掛衝突的外掛會被停用，並記錄一筆指出另一個外掛的錯誤。
