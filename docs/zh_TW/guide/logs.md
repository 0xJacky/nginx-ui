# Nginx 日誌

您可以在瀏覽器中檢視 Nginx 的存取日誌和錯誤日誌。即時追蹤日誌無需任何設定。開啟索引後，還可以搜尋和篩選日誌，檢視流量圖表和訪客地圖。

## 尋找日誌 {#find-a-log}

1. 開啟 **Nginx 日誌** > **日誌列表**。
2. 選擇 **存取日誌** 或 **錯誤日誌** 分頁。
3. 列表較長時，依 **名稱** 或 **路徑** 搜尋。
4. 在日誌所在列點選 **檢視**。

列表包含設定中 `access_log` 和 `error_log` 指定的日誌，以及 Nginx 的預設日誌。**Nginx 日誌** > **存取日誌** 和 **Nginx 日誌** > **錯誤日誌** 會直接開啟預設日誌。在日誌頁面，可以用上方的選擇框切換到其他檔案。

## 即時追蹤日誌 {#follow-a-log-live}

1. 開啟日誌。如果有多個檢視，選擇 **原始**。
2. 保持 **自動重新整理** 開啟，新的日誌行會出現在底部。
3. 向上捲動可以載入更早的日誌行。不在底部時，頁面不會跳轉到新的日誌行。
4. 在 **篩選** 中輸入內容，只顯示符合的日誌行。篩選條件是正規表示式，區分大小寫，只作用於已載入的日誌行。

[唯讀使用者](./user-roles)只能看到頁面開啟期間寫入的日誌行。更早的日誌行、結構化檢視和儀錶板僅限管理員使用。

## 開啟索引 {#turn-on-indexing}

索引會佔用 CPU、記憶體和磁碟空間。索引的大小最多約為日誌的四分之一。

1. 開啟 **Nginx 日誌** > **日誌列表**，點選 **啟用高級索引**。
2. 如果對話方塊提示需要資料庫，點選 **下載 GeoLite2 資料庫** 並等待安裝完成。沒有資料庫時無法點選 **啟用索引**。
3. 點選 **啟用索引**。

Nginx UI 會開始索引列表中的所有日誌，包括輪替和壓縮後的檔案。**索引狀態** 會顯示進度。之後每 15 分鐘讀取一次新的日誌行，請參閱 [IncrementalIndexInterval](./config-nginx-log#incrementalindexinterval)。

如果伺服器無法下載資料庫，可以把 `GeoLite2-City.mmdb` 複製到 `app.ini` 所在目錄，或者在 `app.ini` 中設定 [IndexingEnabled](./config-nginx-log#indexingenabled)，這種方式不需要資料庫。

## 搜尋存取日誌 {#search-an-access-log}

1. 開啟一個存取日誌。開啟索引後，預設顯示 **結構化** 檢視。
2. 設定 **時間範圍**，或在 **快速選擇** 中選擇。
3. 在 **全文搜尋** 中輸入搜尋內容，或填寫單一欄位，例如 IP 位址、狀態或請求路徑。
4. 點選 **搜尋**。

所有條件必須同時滿足。以下搜尋可以回答常見問題：

| 搜尋 | 結果 |
|---|---|
| `status:5xx` | 以伺服器錯誤結束的請求 |
| `ip:203.0.113.0/24 -status:200` | 某個網段中未成功的請求 |
| `path:/api/ rt:>1` | 耗時超過一秒的 API 請求 |
| `"GET /login" -ua:curl` | 包含該片語的請求，不含 curl 發出的請求 |

全部篩選條件請參閱[搜尋語法](./config-nginx-log#search-syntax)。無法辨識的篩選條件會以文字搜尋，頁面會提示是哪一部分。

表格上方的 **頁面瀏覽量**、**獨立訪客** 和 **流量** 等數值統計的是全部搜尋結果。點選欄標題可以排序。

## 搜尋錯誤日誌 {#search-an-error-log}

1. 開啟一個錯誤日誌，選擇 **結構化**。錯誤日誌預設顯示 **原始** 檢視。
2. 在 **等級** 中選擇一個或多個等級。
3. 設定時間範圍，輸入搜尋內容，例如 `upstream timed out`，然後點選 **搜尋**。

展開一列可以檢視原始日誌行。錯誤日誌沒有儀錶板。

## 檢視流量圖表和地圖 {#see-traffic-charts-and-maps}

1. 開啟一個存取日誌，選擇 **儀錶板**。
2. 選擇 **日期範圍**。頁面預設顯示索引中最近的一天。

儀錶板展示造訪量、訪客數、流量和每秒請求數，依小時和依日的圖表，造訪最多的十個 URL，以及瀏覽器、作業系統和裝置。

地圖依國家顯示訪客。在中文介面下，還可以切換到 **中國地圖**，檢視省份和城市。地理位置來自日誌行被索引時所安裝的資料庫。更換資料庫後，請對該日誌點選 **重建**。請參閱 [IP 地理位置](./config-nginx-log#ip-location)。

要檢視每台上游伺服器的請求數、錯誤數和回應時間，請開啟 **上游** > **上游流量**。這需要使用會記錄上游伺服器的日誌格式，請參閱[上游流量](./config-nginx-log#upstream-traffic)。

## 檢視單一站點的流量 {#see-the-traffic-of-one-site}

請為每個站點設定單獨的日誌，否則它的請求會與其他站點一起寫入預設日誌：

```nginx
server {
    server_name example.com;
    access_log /var/log/nginx/example.com.access.log;
    error_log  /var/log/nginx/example.com.error.log;
}
```

然後開啟站點列表，在站點所在列點選 **分析**。此按鈕在開啟索引後出現，會開啟該站點存取日誌的儀錶板。

日誌必須位於 Nginx UI 可以讀取的目錄中：預設日誌所在的目錄、Nginx 的 prefix 目錄，以及 [LogDirWhiteList](./config-nginx#logdirwhitelist) 中的目錄。

## 重建或關閉索引 {#rebuild-or-turn-off-the-index}

- 要重新索引一個日誌，在它所在列點選 **重建**。
- 要重新索引所有日誌，點選 **重建所有索引**。這會先刪除整個索引，因此在完成之前搜尋結果不完整。
- 要停止索引，點選 **停用進階索引**。索引檔案會保留。如需釋放空間，請在此之後刪除 [IndexPath](./config-nginx-log#indexpath) 目錄。

## 疑難排解 {#troubleshooting}

| 問題 | 解決方法 |
|---|---|
| 列表中沒有某個日誌，或頁面提示 `the log path is not under the paths in settings.NginxSettings.LogDirWhiteList` | 日誌必須位於允許的目錄中，請參閱 [LogDirWhiteList](./config-nginx#logdirwhitelist)，並且必須是一般檔案。像官方 Nginx 容器映像檔那樣連結到 `/dev/stdout` 的日誌無法讀取，請參閱[容器中的日誌](./config-nginx-log#logs-in-containers)。 |
| **索引狀態** 為 **錯誤** | 將滑鼠停留在狀態上檢視原因，然後點選 **重建**。 |
| 搜尋結果中缺少新的日誌行 | 它們會在下一次索引時加入。要檢視目前的日誌行，請使用 **原始** 檢視。 |
| **未找到此網站的有效存取日誌路徑** | 站點關閉了日誌，或其日誌不是允許目錄中的一般檔案。 |
| 索引佔用過多記憶體 | 將 [MaxConcurrentIndexTasks](./config-nginx-log#maxconcurrentindextasks) 設為 `1`。 |

## 相關內容 {#related}

- [Nginx 日誌設定](./config-nginx-log)
- [流量情報](./traffic-inspection)，無需日誌檔案即可記錄請求
- [Logrotate](./config-logrotate)
- [Upstream 群組](./upstreams)
