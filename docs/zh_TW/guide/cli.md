# 命令列介面

`nginx-ui ctl` 命令透過管理 API 管理正在執行的 Nginx UI 實例，自 `v2.5.3` 起提供。
它適用於基礎設施即程式碼、設定即程式碼、部署自動化以及遠端維運。

## 建立存取權杖 {#create-an-access-token}

1. 以管理員身分登入 Nginx UI。唯讀使用者也可以建立權杖，但只能選擇讀取範圍。
2. 開啟 **偏好設定** > **存取權杖**，點選 **建立權杖**。
3. 按最小權限原則選擇範圍，並設定到期時間。
4. 立即複製權杖。Nginx UI 不會再次顯示該權杖。

API 範圍如下：

| Scope | 存取權限 |
| --- | --- |
| `api:read` | 管理 API 的 `GET`、`HEAD`、`OPTIONS` 請求，[會執行操作的端點](#get-requests-that-act-on-something)和外掛日誌除外，已儲存的密鑰會被隱藏 |
| `api:write` | 管理 API 的變更請求，同時包含 API 讀取權限，可讀取除外掛表單值以外的已儲存密鑰 |

另外兩個範圍 `mcp:read` 和 `mcp:write` 供 [MCP 用戶端](./mcp)使用。

### 讀取權杖看不到的內容 {#what-a-read-token-does-not-see}

`api:read` 是唯讀角色，永遠不會收到已儲存的密鑰。如果自動化任務需要匯出私鑰或讀取其他已儲存的認證資訊，請使用 `api:write` 權杖。

**遮蔽的值。** 回應保持原有結構和所有非敏感欄位，敏感值會替換為 `__NGINX_UI_REDACTED__`：

- 通知管道的設定值；
- 網站健康檢查的請求標頭值和請求內文；
- 監控、探測與點擊 URL 以及請求路徑中的使用者資訊和查詢參數值，檢查錯誤、標題或通知引用這些 URL 時同樣隱藏；
- DNS 網域名稱中附帶的 DNS 服務商認證資訊；
- 憑證詳情中的私鑰。其中的憑證內容只包含檔案中的憑證，不含同一檔案中的私鑰或其他內容。憑證的驗證選項（`challenge_config`）只顯示 `credential_id` 和布爾值。

**位址。** 已儲存的位址如果帶有密碼、權杖、查詢參數或片段，只顯示通訊協定、主機和連接埠，例如 `http://proxy.example:3128`。無法確定主機時（例如位址缺少通訊協定，或密碼中含有未轉義的 `/`、`?` 或 `#`），顯示為 `__NGINX_UI_REDACTED__`。其他位址完整顯示，除非路徑中的 `@` 導致無法判斷。寫在路徑中的密鑰不會被識別。

- 適用於設定中的代理、映像和端點位址，ACME 帳戶的代理和 CA 位址，自動備份的 S3 端點，以及外掛目錄位址；錯誤或通知引用這些位址時也一樣。位址不是有效 URL 時，相關錯誤只說明這一點。
- 外掛、同步和檢查的狀態訊息中的位址同樣如此：封鎖清單來源和上游探索的最近訊息、憑證部署的訊息、外掛和 DDNS 的最近錯誤、與其他節點同步的結果，以及上游檢查的訊息。
- 有內容被隱藏的外掛目錄位址結尾會帶一個短標記，例如 `#1f0c9ab24d7e`，用於區分相似的位址。在外掛市集端點的 `source` 參數中，請原樣傳回該位址。Nginx UI 重新啟動後標記會改變。

**敏感檔案。** 讀取敏感檔案會傳回 `403` 和錯誤碼 `40019`。適用於 `GET /api/config`、`GET /api/sites/:name`、`GET /api/streams/:name`、`GET /api/snippets/:file`，以及透過 `GET /api/templates/block/:name?origin=custom` 轉譯。敏感檔案包括：

- `.key` 和 `.htpasswd` 檔案；
- 任何包含 PEM 或 PGP 私鑰塊的檔案；
- Nginx 設定在 `ssl_certificate_key`、`ssl_password_file`、`ssl_key_log`（含 `proxy_`、`grpc_`、`uwsgi_` 等模組前綴的變體）、`ssl_session_ticket_key`、`ssl_ech_file`、`quic_host_key`、`auth_basic_user_file` 或 `auth_jwt_key_file` 中引用的檔案。設定按 Nginx 自身的讀取方式解析，並跟隨每一條 `include`。

這些檔案在設定歷史中的版本也會被隱藏，片段清單和範本清單對這類片段只以檔案名稱顯示，不含其標頭資訊。設定目錄下的日誌檔案同樣會被拒絕，搜尋設定清單時也不會比對其內容（遠端節點版本較舊時除外）。憑證和其他設定檔仍可讀取。

**對話和日誌。**

- 讀取助理對話（`GET /api/llm_sessions`、`GET /api/llm_sessions/:session_id` 和 `GET /api/llm_messages`）會傳回 `403`，因為對話是自由文字，其中可能引用設定和認證資訊。
- 讀取較早的日誌行（`GET /api/nginx_log/entries`）也會傳回 `403`。

**遠端節點**（`X-Node-ID`）。

- 如果節點的版本無法確認已執行敏感檔案規則，讀取該節點的任何檔案、網站、Stream 或片段，以及搜尋其設定、網站或 Stream 清單，都會傳回 `403` 和錯誤碼 `40304`，直到該節點升級。該節點的片段清單和範本清單對所有片段只以檔案名稱顯示，不含其標頭資訊。
- 訂閱節點的網站導覽 WebSocket 會傳回 `403` 和錯誤碼 `40301`，因為控制端不會對該訂閱的內容進行遮蔽。請改用 `GET /api/site_navigation`。

### 任何權杖都看不到的內容 {#what-no-token-sees}

以下規則適用於所有服務權杖，包括 `api:write`：

- DNS 認證資訊、ACME 帳戶和自動備份端點會省略認證資訊欄位，包括 S3 密鑰和外掛儲存後端的表單值（`storage_config`）。
- 網站健康檢查中外掛探測類型的表單值（`probe_config`）會替換為 `__NGINX_UI_REDACTED__`，因為該表單由外掛定義，其中任何值都可能是認證資訊。儲存健康檢查時，原樣提交讀取到的 `probe_config`（每個值仍為預留位置）或省略 `probe_config`，只要探測類型和探測目標 URL 不變，就會保留已儲存的值。如需修改探測類型、探測目標或任何一個值，請提交全部值；預留位置與其他值混合提交會被拒絕。
- 即時日誌（`GET /api/nginx_log`）會將 `token`、`X-Secure-Session-ID` 等認證資訊參數的值替換為 `[REDACTED]`，並略去未讀取到開頭的那一行的剩餘部分。遠端節點的版本較舊時，`api:write` 權杖收到的日誌不會被替換。

這只會讓這些值不出現在 API 回應中，並不限制 `api:write` 權杖的其他能力，例如匯出備份。這樣的備份不包含本安裝的認證資訊，參閱[服務權杖建立的備份](./config-backup#backups-made-with-a-service-token)。

### 會執行操作的 GET 請求 {#get-requests-that-act-on-something}

有些端點雖然是 `GET` 請求，卻會執行操作，多數是因為需要開啟 WebSocket。這些端點需要 `api:write` 權杖，對 `api:read` 權杖傳回 `403`，透過 `X-Node-ID` 存取時也一樣：

| 端點 | 作用 |
| --- | --- |
| `/api/domain/:name/cert`、`/api/nodes/:id/domain/:name/cert` | 為本節點或其他節點簽發憑證 |
| `/api/certs/:id/revoke` | 撤銷憑證 |
| `/api/sites/:name/https` | 簽發憑證並為網站啟用 HTTPS |
| `/api/backup` | 建立備份 |
| `/api/llm_messages` | 開啟某個檔案的助理對話，沒有時會建立 |
| `/api/geolite/download` | 替換 GeoLite 資料庫 |
| `/api/system/restart`、`/api/upgrade/perform` | 重新啟動或升級 Nginx UI |

外掛日誌（`GET /api/plugins/:id/logs`）不會執行操作，但同樣需要管理員權限或 `api:write` 權杖，因為外掛可能把密碼或權杖寫進日誌。`v3.6.1` 及更早版本接受 `api:read` 權杖；用它讀取外掛日誌的自動化任務需要改用 `api:write` 權杖。在叢集中，請升級接收請求的節點：已升級的節點無法得知是誰向舊版本節點發出了請求。

Nginx UI 自身的日誌會重複外掛寫入的內容。即時日誌會拒絕 `api:read` 權杖檢視其日誌檔案（`info.log`、`error.log` 及其備份），以及其輸出被重新導向到的檔案，但無法識別系統日誌等副本，也無法識別透過 SFTP 讀取的日誌。請不要把這些檔案放在任何可讀取日誌的目錄中：預設日誌所在目錄、Nginx prefix 目錄，以及 [LogDirWhiteList](./config-nginx#logdirwhitelist)。

`api:read` 權杖存取遠端節點（`X-Node-ID`）時，如果途中的伺服器可能把路徑讀成另一個端點，請求會被拒絕，傳回 `400` 和錯誤碼 `40003`。這類情況包括再次解碼路徑、在名稱中的 `?` 或 `#` 處截斷，以及把反斜線當作斜線，例如 `/api/sites/a%252fhttps` 和 `/api/sites/a%3Fb/logs`。包含控制字元的名稱，以及超過 8 KB 且含有轉義字元的路徑也會被拒絕。其他名稱照常轉送。

### 其他限制 {#other-limits}

MCP 範圍與 API 範圍彼此獨立。授予 `mcp:write` 不會取得管理 API 存取權限，授予 `api:write` 也不會取得 MCP 存取權限。

使用服務權杖開啟的 WebSocket，會在權杖被撤銷、輪替或過期時關閉，也會在其建立者被停用、刪除或更改角色時關閉。

服務權杖無法執行互動式帳戶的安全操作，無法建立或修改互動式使用者、顯示受保護的設定、管理其他服務權杖，也無法開啟 Web 終端。
`api:read` 範圍可以列出和檢視使用者，但使用者的建立、修改、刪除和復原需要已認證的互動式管理員工作階段。

服務權杖永遠無法完成二次驗證，因此 `api:write` 權杖只能在管理員已信任的範圍內管理外掛。權杖可以安裝、更新和啟用由 `official` 或 `verified` 密鑰簽署的外掛套件，也可以停用或解除安裝任意外掛；但不能安裝或啟用 `community` 或 `unsigned` 外掛套件（包括市集中的社群外掛和由受信任發佈者簽署的外掛套件），不能透過 `author_public_key` 指定簽署金鑰，不能核准外掛申請的權限（權限尚未核准的外掛會保持停用，直到管理員核准），不能把 `community` 外掛推送到叢集節點或設為自動同步，不能修改外掛市集源，不能答覆[外掛市集請求](./config-plugin#marketplace-requests)的詢問或關閉其提示，也不能修改決定可安裝內容的設定：外掛部分的 `developer_mode`、`allow_community_plugins`、`allow_insecure_download_url`、`allow_uploads`、`trusted_public_keys`、`marketplace_enabled`、`marketplace_sources` 和 `default_sync_policy`，以及 http 部分的 `github_proxy`（託管在 GitHub 上的外掛目錄和外掛套件經由它取得）。透過 `X-Node-ID` 存取遠端節點時，權杖無法在該節點上安裝、更新、啟用或同步外掛，也無法修改其外掛市集源、答覆其外掛市集請求的詢問或關閉其提示、儲存其外掛設定或 GitHub 代理；停用、解除安裝等其他外掛管理端點仍會被轉送。

服務權杖對[外掛 HTTP 端點](/zh_TW/plugin/http)（`/api/plugins/<外掛 ID>/http/`）的請求不會被轉送。使用 `X-Node-ID` 或 `--node-id` 時，即使權杖的範圍允許該請求，也會傳回 `403` 和錯誤碼 `40306`。請改用在該節點上建立的服務權杖直接呼叫該節點。

## 設定用戶端 {#configure-the-client}

設定存取端點，並將權杖儲存在僅自動化帳戶可讀的檔案中：

```bash
export NGINX_UI_CTL_ENDPOINT=https://nginx-ui.example.com
nginx-ui ctl --token-file /run/secrets/nginx-ui-token users list
```

端點也可透過 `--endpoint` 或 `NGINX_UI_CTL_ENDPOINT` 提供。
權杖可透過 `NGINX_UI_CTL_TOKEN`、`--token-file` 或 `--token-stdin` 提供。
建議優先使用密鑰檔案或標準輸入，避免權杖出現在命令歷史或處理程序參數中。

如果使用私有 CA 憑證，請透過 `--ca-file` 傳入 PEM 憑證鏈。
使用 `--node-id` 可將支援的請求路由到指定叢集節點。
請求在 30 秒後逾時，可使用 `--timeout` 修改，例如 `--timeout 2m`。

### 互動式管理員權杖 {#interactive-administrator-token}

下文的部分命令不接受服務權杖，需要使用已登入管理員的工作階段權杖。Web 介面在 API 請求的 `Authorization` 請求標頭中傳送該權杖，您可以用瀏覽器的開發者工具從中複製。它最長有效 24 小時，並在您登出或修改密碼時失效。

`ctl` 無法完成二次驗證。如果帳戶綁定了第二因素，修改使用者或權杖的命令會傳回 `401`，請改用 Web 介面。

## 常見操作 {#common-operations}

使用 `api:read` 服務權杖列出使用者：

```bash
nginx-ui ctl --token-file /run/secrets/nginx-ui-token users list
```

使用[互動式管理員權杖](#interactive-administrator-token)建立使用者：

```bash
nginx-ui ctl --token-file /run/secrets/admin-session-token users create \
  --name deploy-user --password-file /run/secrets/deploy-user-password
```

::: warning
`users create` 建立的是管理員。如需建立唯讀使用者，請透過通用命令指定角色：

```bash
nginx-ui ctl --token-file /run/secrets/admin-session-token api \
  --method POST --data-file user.json users
```

其中 `user.json` 的內容為
`{"name": "viewer", "password": "<password>", "role": "read_only", "status": true}`。
:::

`users create` 接受的密碼最長 20 個字元，Web 介面和 API 最長 72 個字元。

在跳過安裝流程的部署中，預先定義使用者環境變數仍可用於初始化首個使用者。
安裝完成後，請透過 Web 介面或使用互動式管理員權杖執行 `ctl users create` 來新增使用者。
已啟用雙因素驗證的管理員應使用 Web 介面，以便完成安全工作階段驗證。

列出憑證，並註冊 Nginx UI 伺服器上已存在的憑證檔案：

```bash
nginx-ui ctl --token-file /run/secrets/nginx-ui-token certificates list
nginx-ui ctl --token-file /run/secrets/nginx-ui-token certificates import \
  --name example.com \
  --cert /etc/nginx/ssl/example.com/fullchain.pem \
  --key /etc/nginx/ssl/example.com/privkey.pem
```

專用憑證命令會從輸出中移除憑證與私鑰 PEM 內容，避免 CI 日誌洩露密鑰材料。

檢查憑證的[遷移建議](./cert-migration)（例如 CA 已不再簽發的設定），並忽略或修復它們：

```bash
nginx-ui ctl --token-file /run/secrets/nginx-ui-token certificates audit --include-ignored
nginx-ui ctl --token-file /run/secrets/nginx-ui-token certificates ignore \
  --cert 7 --rule ca_discontinued --reason "moving to another CA"
nginx-ui ctl --token-file /run/secrets/nginx-ui-token certificates unignore --id 3
nginx-ui ctl --token-file /run/secrets/nginx-ui-token certificates fix \
  --cert 7 --rule must_staple_unsupported
```

至少有一則建議需要處理時，`certificates audit` 以狀態 `3` 結束，可用於在管線中攔截。`--cert` 接受憑證 ID，`--all-certs`
表示對所有憑證忽略某則建議。在節點本機上，`nginx-ui cert audit`、`cert ignore`、`cert unignore` 和 `cert fix`
無需服務執行、也無需權杖即可完成同樣的操作，詳見遷移指南中的[命令列](./cert-migration#command-line)一節。

檢視和控制 Nginx：

```bash
nginx-ui ctl --token-file /run/secrets/nginx-ui-token nginx status
nginx-ui ctl --token-file /run/secrets/nginx-ui-token nginx test
nginx-ui ctl --token-file /run/secrets/nginx-ui-token nginx reload
nginx-ui ctl --token-file /run/secrets/nginx-ui-token nginx restart
```

## 呼叫任意管理 API {#call-any-management-api}

通用 `api` 子命令可覆蓋尚未提供專用命令的管理操作：

```bash
nginx-ui ctl --token-file /run/secrets/nginx-ui-token api 'sites?page=1'
nginx-ui ctl --token-file /run/secrets/nginx-ui-token api \
  --method POST --data-file site.json sites
```

路徑會解析到 `/api` 之下。
查詢字串會被保留，但會拒絕絕對 URL，以防認證資訊被重新導向到其他主機。
請求內文和回應內文大小限制為 16 MiB。

## 錯誤輸出 {#errors}

API 拒絕請求時，`ctl` 會把 HTTP 狀態碼和錯誤訊息寫到標準錯誤，並以狀態 `1` 結束。帶有錯誤碼的錯誤，結尾會附上範圍和錯誤碼：

```text
Nginx UI API returned HTTP 403: service tokens are not accepted for the HTTP endpoints of a plugin on a remote node. Call that node directly with one of its own service tokens (middleware error 40306)
```

該行以日期和時間開頭。如果回應中除訊息外還有其他內容（例如未通過驗證的欄位），或者回應不是 JSON，`ctl` 會原樣輸出回應。指令碼應根據範圍和錯誤碼判斷，而不是訊息的措辭。

## 權杖生命週期 {#token-lifecycle}

列出、建立、輪替和撤銷服務權杖需要[互動式管理員權杖](#interactive-administrator-token)。對於綁定了第二因素的帳戶，只有 `tokens list` 可用，請改在 **偏好設定** > **存取權杖** 中管理權杖：

```bash
nginx-ui ctl --token-file /run/secrets/admin-session-token tokens list
nginx-ui ctl --token-file /run/secrets/admin-session-token tokens create \
  --name ci --scope api:write --expires-at 2027-01-01T00:00:00Z
nginx-ui ctl --token-file /run/secrets/admin-session-token tokens rotate TOKEN_ID
nginx-ui ctl --token-file /run/secrets/admin-session-token tokens revoke TOKEN_ID
```

輪替會立即使舊權杖失效。撤銷為永久操作。

## 相關文件 {#related}

- [使用者與登入](./users)
- [使用者角色](./user-roles)
- [MCP](./mcp)
- [憑證遷移指南](./cert-migration)
