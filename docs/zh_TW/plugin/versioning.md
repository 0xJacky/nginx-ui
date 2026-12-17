---
outline: [2, 3]
---

# 版本與相容性

外掛中有三個版本號，它們的意義各不相同：

| 版本 | 位置 | 表示什麼 |
| --- | --- | --- |
| `api_version` | `plugin.json` 和交握 | 外掛協定的世代，目前為 `1`。 |
| `version` | `plugin.json` | 外掛本身的發佈版本，使用語意化版本。 |
| `min_nginx_ui_version` | `plugin.json` | 外掛支援的最低 Nginx UI 版本。 |

## 協定世代 {#the-protocol-generation}

只有協定發生不相容的變更時，`api_version` 才會改變：例如刪除欄位、重新命名鍵、錯誤碼的意義改變。在同一世代內，協定只會增加內容：新的選用欄位、新的能力、新的事件、新的宿主方法、新的插槽。以下兩條規則保證了雙向相容：

- **忽略不認識的內容。** 外掛忽略它不認識的 JSON 成員、事件類型和插槽名稱，因此較新的 Nginx UI 不會破壞它。
- **不要依賴選用內容。** 外掛把每個選用欄位都視為可能缺少，因此不傳送該欄位的較舊 Nginx UI 也能正常運作。

外掛的 `api_version` 必須等於 Nginx UI 實作的世代。兩者之間沒有協商：不一致時交握會失敗，並給出明確的錯誤。當第二代出現時，兩代會並列提供文件，直到第一代在事先通知後退役。

## 外掛版本 {#the-plugin-version}

`version` 由你決定。請使用語意化版本：需要使用者採取行動的變更提升主版號，新功能提升次版號，修正提升修訂號。`1.2.0-beta.1` 這樣的預發佈版本會讓該版本進入較不穩定的[發佈通道](./catalog.md#release-channels)。

## 最低 Nginx UI 版本 {#the-minimum-nginx-ui-version}

`min_nginx_ui_version` 指定外掛支援的最低 Nginx UI 版本，例如因為外掛使用了該版本新增的宿主方法或插槽：

```json [plugin.json]
"min_nginx_ui_version": "3.0.0"
```

不帶預發布後綴的版本也接受該版本的預發布版本：需要 `3.0.0` 的外掛可以在 `3.0.0-beta.1` 上執行。如果要求至少某個預發布版本，請寫明它，例如 `3.0.0-rc.2`。

它僅供建議。Nginx UI 會顯示它，也可能拒絕啟用需要更新版本的外掛，但它不屬於協定，外掛仍應檢查自己使用的選用功能是否存在。在瀏覽器套件中，請偵測執行環境的選用成員（例如 `registry.loadChunk`）是否存在，而不是依賴版本號。

## 瀏覽器執行環境的破壞性變更 {#breaking-changes-in-the-browser-runtime}

並非所有破壞性變更都會改變 `api_version`。瀏覽器套件執行在 Nginx UI 頁面中，主機執行環境獨立於外掛協定，因此不觸及伺服器協定、卻會破壞已安裝瀏覽器套件的變更仍保持 `api_version` 為 `1`。瀏覽器執行環境的破壞性變更由 `min_nginx_ui_version` 與功能偵測來管理：

- 沒有已核准 `core_api` 的外掛，除 `GET /dns_credentials` 相容例外外，`registry.coreHttp` 的每次呼叫都會被拒絕，`window.NginxUI.shared.http` 已移除。遷移方式：宣告 `core_api`，改用 `registry.coreHttp`，並注意在更新中加入該權限後，外掛會維持停止，直到操作員核准。
- 靜態頁面執行在具有非透明來源的沙箱中，`nginx-ui:token` 訊息已移除。遷移方式：透過 `nginx-ui:http` 呼叫外掛，以 `location.origin` 為目標，檢查 `event.source` 和 `event.origin`，並停止使用主機儲存空間、Cookie、DOM、表單、彈出視窗或下載。

發生此類破壞時，即使 `api_version` 不變，也應提升外掛主版號。將 `min_nginx_ui_version` 設為首個執行此變更的版本；該版本號在發佈時確定。較舊的主機可能仍公開 `window.NginxUI.shared.http` 並回應 `nginx-ui:token`，因此不能靠成員缺少來做向後相容的功能偵測：請正向偵測新行為，不要在低於 `min_nginx_ui_version` 的主機上假定舊行為已消失。
