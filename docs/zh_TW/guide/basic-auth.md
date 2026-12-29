---
outline: [2, 3]
---

# 密碼檔案

密碼檔案儲存可以透過 HTTP 基本認證登入網站的使用者。Nginx UI 負責管理這些使用者，您在網站編輯器中為 server 或 location 選擇檔案。
密碼檔案列在 **密碼檔案** 頁面中。

## 建立密碼檔案 {#create-a-password-file}

1. 開啟 **密碼檔案**，點選 **建立密碼檔案**。
2. 填寫 **名稱**。**識別碼** 由名稱產生，用作檔案名稱，例如 Nginx 設定目錄中的 `nginx-ui/auth/staff.htpasswd`。識別碼之後不能
   修改，因此重新命名不會影響網站。
3. 選擇 **密碼雜湊**。除非網站還會部署到[使用其他系統的節點](#password-hashes)，否則保持 **自動** 即可。
4. 點選 **建立**。
5. 為每個使用者填寫 **使用者名稱** 和 **密碼**，然後點選 **新增使用者**。

Nginx 在每次請求時都會讀取該檔案。新增使用者、修改密碼或刪除使用者立即生效，無需重新載入。沒有使用者的檔案不允許任何人登入。

使用者名稱最多 64 個字元，可以使用字母、數字和 `. _ @ + -`，並以字母或數字開頭。密碼最多 128 位元組。

如果頁面將某個檔案標記為 **缺失**，表示它已從磁碟上刪除，Nginx 會拒絕使用它的網站的所有訪客。新增使用者會重新建立該檔案。

## 刪除密碼檔案 {#delete-a-password-file}

檔案缺失時 Nginx 會拒絕所有訪客，因此只有沒有任何地方使用的密碼檔案才能刪除。Nginx UI 會在網站（包括已停用的網站）、`conf.d`、
`snippets`、`nginx.conf` 以及它們引用的所有檔案中尋找使用情況。無法解析的檔案只要包含該密碼檔案的路徑，就視為正在使用。如果某個
檔案完全無法讀取，Nginx UI 會拒絕刪除密碼檔案。**被使用於** 欄會列出相關的網站和檔案。

## 保護網站 {#protect-a-site}

在編輯器中開啟網站，在 **密碼保護** 下選擇檔案，然後儲存網站。

- **在 server 上** 設定時，對所有沒有單獨設定的 location 生效。
- **在 location 上**，您可以繼承 server 的設定、不要求密碼，或使用另一個檔案。

Nginx UI 會加入以下指令：

```nginx
auth_basic "Restricted";
auth_basic_user_file nginx-ui/auth/staff.htpasswd;
```

您可以在指令中修改引號內的文字，選擇其他檔案時會保留它。

server 受保護時，ACME 驗證的 location（`/.well-known/acme-challenge`）保持開放，以便憑證可以續期。

::: warning 基本認證的限制
- 瀏覽器在每次請求中都會傳送密碼，因此只應透過 HTTPS 使用。
- 如果由 `return` 或 `rewrite` 指令回應請求，Nginx 不會要求密碼，因為這些指令在檢查之前執行。
- 同時使用[存取清單](./access-lists)的網站預設要求兩者都符合。如果只需符合其中之一，參見 Nginx 的 `satisfy` 指令。
:::

## 既有的密碼檔案 {#existing-password-files}

Nginx UI 從不修改不是由它建立的密碼檔案。它只管理 Nginx 設定目錄下 `nginx-ui/auth` 中的檔案，其他目錄中的同名檔案不受管理。已經使用
這類檔案的 server 或 location 會顯示為 **自訂規則**。要改用受管理的檔案，請先刪除 `auth_basic` 和 `auth_basic_user_file` 指令。

## 密碼雜湊 {#password-hashes}

密碼檔案中只儲存雜湊。頁面和下文的 API 從不傳回雜湊，也不會將其寫入稽核日誌。這些檔案與設定目錄中的私鑰等其他機密檔案遵循相同的規則：
可以編輯設定的使用者能在 **管理設定** 中開啟它們，唯讀的服務權杖則不能；它們也包含在 Nginx 設定的備份中。

Nginx 能驗證哪些格式取決於它所在的系統：

| 格式 | Linux（Debian、Alpine 等） | OpenWrt | macOS | Windows |
| --- | --- | --- | --- | --- |
| SHA-512（`$6$`） | 支援 | 不支援 | 不支援 | 不支援 |
| Apache MD5（`$apr1$`） | 支援 | 支援 | 支援 | 支援 |

**自動** 在 Linux 上使用 SHA-512，在 OpenWrt 和其他系統上使用 Apache MD5。這裡以 Nginx 執行的系統為準，即使 Nginx UI 執行在容器中，
並控制另一個容器中或透過 SSH 連線的 Nginx，也是如此。既有的雜湊在修改密碼之前保持原格式。如果攻擊者取得了檔案，Apache MD5 的防護
能力要弱得多，因此使用它時請設定較長的隨機密碼。

::: danger 使用其他系統的節點
網站及其密碼檔案會原樣複製到節點。如果其中有節點執行 Windows、macOS 或 OpenWrt，請在新增使用者之前選擇 **Apache MD5**。SHA-512 密碼在
這些系統上無法使用，而 Windows 版 Nginx 甚至會將雜湊本身當作密碼接受。
:::

不提供 bcrypt。並非所有 Linux 系統都支援它，而且 Nginx 在 worker 程序中為每個請求驗證密碼，較慢的雜湊會拖慢其他請求。

## 叢集 {#cluster}

網站同步到其他節點時，它使用的受管理密碼檔案會一併複製，包括只在網站引用的檔案中指定的密碼檔案。之後對使用者的修改會傳送到相同的
節點。節點收到檔案後會重新載入一次 Nginx。

節點在背景更新，因此頁面上顯示的修改可能尚未到達所有節點。某個節點無法更新時，您會收到包含節點和檔案名稱的通知。在節點更新之前，
**已刪除的使用者和舊密碼在該節點上可能仍然有效**。Nginx UI 會在 30 秒後重試，之後逐漸拉長間隔，持續約 80 分鐘，並在節點重新上線時
重新開始。已停用的節點在重新啟用後更新，在此之前不會傳送通知。節點更新完成後，您會收到另一則通知。如果由於 Nginx UI 的資料庫被鎖定
而無法儲存通知，則在資料庫空閒後補發，約一小時後放棄。

Nginx UI 重新啟動後不再繼續重試。請將網站同步到該節點，或修改檔案中的某個使用者，以重新傳送。

修改會傳送到使用該檔案的**網站**所在的節點。如果節點只在您自己部署的檔案（例如 `conf.d` 中的檔案）中使用它，則不會收到修改。刪除密碼
檔案不會刪除節點上的副本，除非該節點錯過了先前對該檔案的修改。

## API {#api}

| 方法 | 路徑 | 請求主體 |
| --- | --- | --- |
| `GET` | `/api/basic_auth_files` | |
| `POST` | `/api/basic_auth_files` | `name`、`slug`、`hash_format` |
| `POST` | `/api/basic_auth_files/:id` | `name`、`hash_format` |
| `DELETE` | `/api/basic_auth_files/:id` | |
| `POST` | `/api/basic_auth_files/:id/users` | `username`、`password` |
| `PUT` | `/api/basic_auth_files/:id/users/:username` | `password` |
| `DELETE` | `/api/basic_auth_files/:id/users/:username` | |

`hash_format` 為 `auto`、`sha512` 或 `apr1`。

修改操作需要帶有 `api:write` 權限範圍的存取權杖。

## 相關內容 {#related}

- [選擇防護方式](./protect-sites)
- [存取清單](./access-lists)
- [節點與命名空間](./nodes-and-namespaces)
