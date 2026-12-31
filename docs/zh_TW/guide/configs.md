# 設定檔

**管理設定** 是 Nginx 設定目錄的檔案管理員，適合編輯既不是網站也不是 Stream 的檔案，例如 `nginx.conf` 或 `conf.d` 中的檔案。其他檔案可以使用[網站](./sites)、[Stream](./streams) 和[片段](./snippets)，它們提供表單和更多檢查。

修改檔案需要管理員權限。[唯讀使用者](./user-roles)可以檢視檔案，但看不到私鑰、密碼檔案等機密內容。如果您的帳號啟用了多重因素驗證，Nginx UI 會在修改前要求驗證。

## 尋找和編輯檔案 {#find-and-edit-a-file}

1. 開啟 **管理設定**。點選 **修改** 開啟資料夾或檔案。**搜尋** 會同時尋找名稱和內容。
2. 編輯文字。**格式化代碼** 可以整理縮排。
3. 點選 **儲存**。

Nginx UI 會寫入檔案，測試整個 Nginx 設定並重新載入 Nginx。如果測試或重新載入失敗，會恢復原來的檔案並顯示錯誤。您的文字仍保留在編輯器中，修正後可以再次儲存。

列表中的星號用於收藏檔案，收藏的檔案會顯示在 **首頁**。

## 建立檔案或資料夾 {#create-a-file-or-a-folder}

1. 開啟要存放它的資料夾。
2. 點選 **建立檔案** 或 **建立資料夾**。
3. 對於檔案，在右側輸入名稱，填寫內容，然後點選 **儲存**。

新檔案與修改一樣會經過測試。如果 Nginx 拒絕，檔案會被移除。

允許使用以下名稱：

| 資料夾 | 名稱 |
| --- | --- |
| 任意 | 以 `.conf` 結尾的名稱，以及標準檔案 `mime.types`、`fastcgi_params`、`fastcgi.conf`、`scgi_params`、`uwsgi_params`、`proxy_params`、`koi-utf`、`koi-win` 和 `win-utf` |
| 除網站和 Stream 資料夾之外 | 憑證、金鑰和密碼檔案：`.pem`、`.crt`、`.cer`、`.key`、`.csr`、`.crl`、`.ca-bundle` 和 `.htpasswd` |
| `sites-*` 和 `streams-*` | 還可以使用沒有副檔名的名稱或網域名稱，但不能使用其他檔案類型的副檔名，例如 `.php`、`.txt` 或 `.sh` |

內容必須是 UTF-8 文字。

## 比較和恢復版本 {#compare-and-restore-versions}

每次儲存修改時，Nginx UI 都會保留之前的內容。

1. 開啟檔案，點選 **歷史**。
2. 選擇一個版本並點選 **與目前設定比較**，或者選擇兩個版本並點選 **比較所選項目**。
3. 點選所需版本上方的 **恢復此版本**，其內容會進入編輯器。
4. 點選 **儲存**。

## 重新命名或刪除 {#rename-or-delete}

**重新命名** 和 **刪除** 位於列表中。刪除時，需要輸入對話框中顯示的確認文字。

::: warning 注意
- 重新命名和刪除不會測試設定，也不會重新載入 Nginx。如果其他檔案仍引用原來的名稱，Nginx 會在下一次測試、重新載入或啟動時失敗。請先移除對應的 `include`。
- 刪除檔案會同時刪除它的歷史記錄。刪除資料夾會刪除其中的所有內容。
:::

`nginx.conf` 以及 `sites-available`、`sites-enabled`、`streams-available`、`streams-enabled` 和 `conf.d` 資料夾不能刪除。由 [Ingress](./ingress) 管理的網站或上游檔案在這裡是鎖定的。

## 將檔案傳送到其他節點 {#send-files-to-other-nodes}

### 單一檔案 {#one-file}

1. 開啟檔案，在右側的 **部署** 中選擇節點。
2. 勾選 **覆寫**，以取代節點上的同名檔案。不勾選時，已有該檔案的節點會拒絕接收。
3. 點選 **儲存**。

之後每次儲存都會再次傳送檔案，因此請保持 **覆寫** 勾選，使節點保持最新。重新命名會在這些節點上重複執行。刪除檔案時，可以在對話框中選擇同時刪除它的節點。

### 整個資料夾 {#a-whole-folder}

1. 在列表中點選資料夾的 **部署**。
2. 選擇節點，然後點選 **確定**。**覆寫** 預設勾選。

資料夾中的所有設定檔會一次傳送。之後在其中建立或儲存的檔案也會傳送到相同的節點。

每個節點在使用檔案之前都會先測試，如果該節點的 Nginx 拒絕，就會復原。單一檔案的結果會以通知顯示。關於已停用的節點，參見[同步到其他節點的設定檔和憑證](./manage-multi-host-nginx-with-cluster#configuration-files-and-certificates-synced-to-other-nodes)。

## 受限指令 {#restricted-directives}

有些指令會把程式碼載入 Nginx，或者讓 Nginx 寫入檔案、以更高的權限執行。未經確認，Nginx UI 不會儲存這些指令。網站、Stream 和被引用的檔案同樣適用。

| 受限內容 | 範例 |
| --- | --- |
| njs 和 Perl | `js_*`、`perl`、`perl_*`，以及載入其模組的 `load_module` |
| Nginx 啟動時執行的 Lua | `init_by_lua*`、`lua_package_path`、`lua_package_cpath` |
| RTMP 模組的指令 | `exec`、`exec_*` |
| OpenSSL 引擎 | `ssl_engine`、以 `engine:` 開頭的金鑰 |
| 讓 Nginx 在日誌、快取和暫存目錄之外寫入檔案 | `access_log /etc/cron.d/job`、`access_log /etc/nginx/logs/site.log` |
| 來自其他位置的檔案 | Nginx 設定目錄和 `/etc/letsencrypt` 等少數系統目錄之外的 `include`、模組目錄之外的 `load_module` |
| 提高 Nginx 的權限 | `master_process off`、`docker` 或 `sudo` 等 worker 使用者群組 |
| 容器執行環境的控制通訊端 | `proxy_pass http://unix:/var/run/docker.sock:/` |

要儲存這樣的檔案：

1. 為您的帳號啟用[多重因素驗證](./mfa)。未啟用時，Nginx UI 會拒絕儲存，並提供 **前往設定** 按鈕。
2. 點選 **儲存**。**套用受限的 nginx 指令？** 對話框會列出這些指令以及包含它們的檔案，並說明每條指令受限的原因。如果原因是所儲存檔案中的路徑，還會顯示該路徑。改用允許的路徑就不需要確認。
3. 確認這些指令由您撰寫，或者來源可信，然後點選 **仍然套用**。

::: warning 注意
只確認您理解的內容。這些指令可能讓撰寫者控制整台伺服器。
:::

- 包含受限指令的檔案不會傳送到其他節點。請在每個需要它的節點上分別儲存。
- [存取權杖](./cli)和 [MCP](./mcp) 不能儲存這些指令。
- `user root` 一律會被拒絕。

### 日誌路徑 {#log-paths}

`access_log` 和 `error_log` 本身不受限制，受限的只是某些路徑。請使用 Nginx 日誌目錄下的絕對路徑，該目錄通常是 `/var/log/nginx/`。子目錄也可以，但需要先建立，因為 Nginx 不會自動建立：

```nginx
access_log /var/log/nginx/example.com/access.log;
```

- Nginx 設定目錄受保護，例如 `/etc/nginx/logs/site.log`。當 Nginx 的 prefix 是 `/etc/nginx` 時，`logs/site.log` 這樣的相對路徑也會落在該目錄中。`LogDirWhiteList` 不會改變這一點。
- 如果日誌目錄在其他位置，例如 `/data/logs`，管理員可以把它加入 [`LogDirWhiteList`](./config-nginx#logdirwhitelist)。

在編輯器中，管理員看到的是上文所述的確認對話框（其中會寫明路徑），而不是錯誤訊息。對於被引用的檔案，對話框只寫明指令和檔案。

## 疑難排解 {#troubleshooting}

| 訊息 | 原因和解決方法 |
| --- | --- |
| **檔案名稱不允許** | 名稱不符合上表的規則。請加上 `.conf`。 |
| **包含的路徑不是一般檔案** | 某個 `include` 匹配到了資料夾或裝置。請使用更精確的匹配模式。 |
| **… 的記錄檔路徑位於受保護的位置，或者無法檢查** | 參見[日誌路徑](#log-paths)。如果路徑已經在日誌目錄中，請檢查 Nginx UI 能否連線到執行 Nginx 的伺服器或容器。 |
| **包含的檔案 … 中 … 的記錄檔路徑不被允許** | 該路徑寫在訊息提到的檔案裡。請開啟該檔案，按[日誌路徑](#log-paths)中的說明修改。 |
| **檔案已存在** | 已有同名檔案。請開啟它，或者換一個名稱。 |

## 相關內容 {#related}

- [網站](./sites)
- [片段](./snippets)
- [Nginx 設定](./config-nginx)
- [節點和命名空間](./nodes-and-namespaces)
- [備份與還原](./backup-restore)
