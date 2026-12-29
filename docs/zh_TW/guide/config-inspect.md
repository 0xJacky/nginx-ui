# 流量檢測

- 版本：`>= v3.5.0`

流量檢測（選單中的 **流量情報**）會檢查所選站點的請求和所選 Stream 的工作階段中是否存在攻擊，並將它們保存在獨立的資料庫
`inspect.db` 中。Nginx 透過 syslog 將請求傳送給 Nginx UI，因此不會讀取或寫入存取日誌檔案。此功能預設關閉。請在
**偏好設定** > **流量情報** 中開啟，然後在 **流量情報** > **覆蓋率** 中選擇要檢測的站點和 Stream。操作步驟請參閱[流量情報](./traffic-inspection)。

在設定中關閉檢測時，Nginx UI 會從所有已檢測的站點和 Stream 中移除用於檢測的 syslog `access_log`，並從 `nginx.conf` 中移除日誌格式；
重新開啟時會將它們還原。如果您自己的檔案中使用了該日誌格式，則會保留。這樣 Nginx 就不會向無人監聽的連接埠傳送資料。Nginx UI 自身重新啟動期間，Nginx 可能會記錄幾行
`send() failed (111: Connection refused)`，Nginx UI 恢復執行後便會停止。

解除安裝 Nginx UI 或回退到不含此功能的版本之前，請先關閉檢測：沒有其他途徑會移除這些 `access_log`，否則 Nginx 會為每個請求記錄一次上述錯誤。

[唯讀使用者](./user-roles)和不含寫入權限的存取權杖可以檢視總量、趨勢、用戶端、封鎖，以及主機、國家、狀態碼等排行。單一請求、檢測結果、匯出，
以及所有與路徑和 User-Agent 有關的內容（包括排行和篩選），僅限管理員檢視。

```ini
[inspect]
Enabled              = true
ListenAddress        = 127.0.0.1:51400
DatabasePath         =
RetentionHours       = 72
FindingRetentionDays = 30
MaxDatabaseMB        = 512
MaxEventsPerSecond   = 50
CaptureHeaders       = X-Request-Id
CaptureRequestBody   = false
MaxBodyBytes         = 4096
CountryLookup        = true
Mode                 = observe
AutoBlockScore       = 60
AutoBlockMinutes     = 60
```

## Enabled

- 類型：`bool`
- 預設值：`false`

啟動 syslog 接收器和檢測。設為 `false` 時不會記錄任何內容。

## ListenAddress

- 類型：`string`
- 預設值：`127.0.0.1:51400`

接收器監聽的 UDP 位址。Nginx 會向該位址傳送資料，因此必須確保 Nginx 能夠存取它，而其他人不能存取：任何能向該位址傳送資料的人都可以
偽造從未發生過的請求。如果 Nginx 執行在另一台主機或另一個容器中，請監聽僅該網路可達的位址，並對其他來源關閉此連接埠。Nginx UI 在容器中
執行並管理宿主機 Nginx 時也是如此：此時 `127.0.0.1` 對 Nginx 而言是宿主機，對 Nginx UI 而言則是容器自身。

在 `app.ini` 中修改該位址後，Nginx UI 會在下次啟動時將已檢測的站點和 Stream 指向新位址。您手動指向其他位址（例如容器名稱）的設定會保持不變。

## DatabasePath

- 類型：`string`
- 預設值：與 `app.ini` 同目錄的 `inspect.db`

檢測資料的 SQLite 檔案。它與主資料庫分開存放，因此可以單獨清理、壓縮或刪除，不會影響 Nginx UI 保存的設定。

## RetentionHours

- 類型：`int`
- 預設值：`72`

單一請求和 Stream 工作階段的保留時長（小時）。

## FindingRetentionDays

- 類型：`int`
- 預設值：`30`

檢測結果以及圖表所用的每分鐘彙總資料的保留天數。它們佔用空間較小，因此保留時間比請求更長。

## MaxDatabaseMB

- 類型：`int`
- 預設值：`512`
- 最小值：`16`

`inspect.db` 的容量上限（MB）。資料超出上限時會刪除最舊的記錄，直到只佔用上限的 80%：先刪除請求，再刪除每分鐘彙總資料，最後才刪除檢測
結果。在此之前，彙總資料和檢測結果會各自先縮減到上限的 30%，並優先刪除嚴重程度最低的檢測結果，避免它們擠掉所有請求。彙總資料每分鐘最多保留 500 個主機名稱，其餘主機名稱（例如傳送到預設站點的隨機 `Host` 請求標頭）計入 `(other)`。

## MaxEventsPerSecond

- 類型：`int`
- 預設值：`50`

每秒保存的一般請求數量。超出部分仍會被檢測，也會計入圖表。存在 info 級別以上檢測結果或狀態碼為 5xx 的請求，保存上限為該值的十倍。

Nginx 不會等待 Nginx UI。當請求速率極高（例如遭受洪泛攻擊）時，Nginx UI 可能來不及讀取 Nginx 傳送的全部資料。在 Linux 上，流量情報頁面會提示
統計資料中缺少了多少請求。

## CaptureHeaders

- 類型：`string`，每個請求標頭重複一次該設定項

除每個請求預設記錄的請求標頭之外，還需要記錄的請求標頭。預設記錄的包括 `Host`、`User-Agent`、`Referer`、`Content-Length`、
`Authorization`，以及 `Accept`、`Content-Type`、`Cookie`、`Origin`、`Sec-Fetch` 系列和 `X-Forwarded` 系列等常見請求標頭。

已知的憑證不會被保存：`Authorization`、`Cookie`、API 金鑰和權杖類請求標頭的值，以及 URL 和請求本文中憑證參數的值，都會在寫入前被取代。
憑證是根據請求標頭或參數的名稱識別的，因此名稱無法體現其用途的金鑰，或直接寫在路徑中的金鑰，會按原樣保存。

## CaptureRequestBody

- 類型：`bool`
- 預設值：`false`

記錄請求本文。Nginx 只能提供其讀入記憶體的請求本文，例如大小不超過 `client_body_buffer_size` 的代理請求。表單、JSON 和 XML 請求本文中的
密碼和權杖欄位會被隱去，但其他個人資料會按原樣保存，請僅在允許留存這些資料的情境下開啟。

## MaxBodyBytes

- 類型：`int`
- 預設值：`4096`

請求本文中被保存部分的位元組數。`0` 表示使用預設值，負數表示不保存。

## CountryLookup

- 類型：`bool`
- 預設值：`true`

使用 Nginx UI 內建的國家資料庫，為每個請求加入用戶端所在的國家。

## Mode

- 類型：`string`，`observe` 或 `enforce`
- 預設值：`observe`

::: warning `enforce` 是實驗性功能
一般訪客可能會被誤封：

- 其他網站可以讓訪客的瀏覽器向您的站點傳送看起來像攻擊的請求，例如透過隱藏的圖片。每分鐘最多增加 30 分的限制只能延緩誤封，無法避免。
- 使用同一位址的所有人（例如同一辦公室、行動網路或代理）會被一起封鎖。
- 搜尋內容或表單中可能包含看起來像攻擊的文字。

要解除封鎖，請開啟 **流量情報** > **封鎖** 並移除對應的封鎖，Nginx 會在幾秒內重新放行該用戶端。風險分數不會歸零，在被移除的封鎖原定到期之後，如果再次出現檢測結果，
該用戶端可能會再次被封鎖；如需避免，請在同一頁面將其位址加入 **例外**。切換回 `observe` 後不會再產生新的封鎖，已有的封鎖會持續到到期或被移除。站點未套用
流量檢測類型的封鎖清單來源時，不會攔截任何人。

請先使用 `observe` 模式執行一段時間，並在 **流量情報** > **用戶端** 中檢視哪些用戶端會被封鎖。
:::

`observe` 只記錄請求並為用戶端評分。`enforce` 還會封鎖風險分數達到 `AutoBlockScore` 的用戶端，時長為 `AutoBlockMinutes`。封鎖透過
流量檢測類型的封鎖清單來源傳遞給 Nginx，站點套用它的方式與其他封鎖清單來源相同；在您建立該來源並套用到站點之前，不會攔截任何請求。

每個含有檢測結果的請求會按其中最嚴重的一項增加用戶端的風險分數，每分鐘最多增加 30 分，分數每小時減半：

| 檢測結果 | 增加分數 |
|---|---|
| 嚴重（critical），例如命令注入或 Log4Shell | 20 |
| 高（high），例如 SQL 注入、路徑穿越或請求洪泛 | 10 |
| 中（medium），例如跨站腳本或掃描器 User-Agent | 5 |
| 低（low），例如探測管理後台或異常方法，且伺服器回傳 4xx 或 5xx | 2 |
| 低（low），且伺服器正常回應 | 0 |
| 資訊（info），例如缺少 User-Agent | 0 |

因此，在 `/wp-admin/` 中工作的編輯人員和沒有 User-Agent 的腳本不會因為正常請求而被封鎖，WebDAV 用戶端也不會因其使用的方法而被封鎖，
無論回應結果如何。對未攜帶憑證的請求回傳的 401，以及由 Nginx 自身回傳的 403，不計為登入失敗。但是，一分鐘內出現大量 404 回應仍會被視為
路徑掃描，WebDAV 用戶端也不例外。UDP 工作階段不計分，因為其來源位址可以偽造。透過 PROXY 協定獲得的位址，僅當傳送它的對端是本機位址、私有位址或
屬於 `TrustedProxies` 時才會被封鎖。

迴路位址、私有位址、[auth](./config-auth) 部分的 `IPWhiteList` 和 `TrustedProxies`，以及 **流量情報** > **封鎖** 中的例外，永遠不會被
自動封鎖。封鎖到期後，最多可能還會在 Nginx 中保留兩分鐘。過期超過一天的封鎖會被刪除。

::: warning 位於 CDN 或負載平衡之後
流量檢測使用 Nginx 寫入 `$remote_addr` 的位址。位於 CDN（如 Cloudflare）或負載平衡之後時，該位址是代理的位址而不是訪客的位址，除非
Nginx 透過 [realip 模組](https://nginx.org/en/docs/http/ngx_http_realip_module.html) 還原訪客位址：

```nginx
set_real_ip_from 173.245.48.0/20;  # CDN 的所有位址範圍
real_ip_header   CF-Connecting-IP; # 或 X-Forwarded-For
```

否則，一個攻擊者就能抬高所有訪客共用的代理位址的分數，`enforce` 模式會封鎖該代理，導致所有經由它存取的使用者都無法開啟站點。請先設定
realip 模組，或將 CDN 的位址範圍加入例外，並在 **用戶端** 頁面顯示訪客的真實位址之前保持 `observe` 模式。
:::

## AutoBlockScore

- 類型：`int`
- 預設值：`60`

實驗性的 `enforce` 模式封鎖用戶端的風險分數。

## AutoBlockMinutes

- 類型：`int`
- 預設值：`60`

自動封鎖持續的分鐘數。
