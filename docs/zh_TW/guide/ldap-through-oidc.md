# LDAP 與 Active Directory

Nginx UI 本身不直接連線至 LDAP 伺服器。如需使用 LDAP 或 Active Directory 帳戶登入，請在中間部署一個身分提供者：由它讀取目錄並驗證密碼，Nginx UI 則透過 [OpenID Connect](./config-oidc) 讓使用者登入。

```mermaid
flowchart LR
  accTitle: 身分提供者位於 Nginx UI 與目錄之間
  accDescr: 瀏覽器開啟 Nginx UI，並在身分提供者處登入。Nginx UI 與身分提供者使用 OpenID Connect。只有身分提供者透過 LDAPS 存取 LDAP 或 Active Directory。
  B["瀏覽器"] --> U["Nginx UI<br/>使用者、角色"]:::ui
  B -->|"登入"| P["身分提供者<br/>登入、MFA"]
  U <-->|"OpenID Connect"| P
  P -->|"LDAPS"| L["LDAP / AD<br/>帳戶、群組"]
```

本指南使用 [authentik](https://goauthentik.io)。選單名稱以 authentik 2026.11 為準，其他版本可能有所不同。使用其他產品時，請參閱[其他提供者](#other-providers)。

最終效果：

- 使用者使用目錄帳戶登入，Nginx UI 在首次登入時建立對應的使用者；
- 目錄群組 `nginx-ui-admins` 的成員是[管理員](./user-roles)；
- `nginx-ui-users` 的成員是唯讀使用者；
- 其他人都會被拒絕。

## 準備工作 {#before-you-start}

- 在目錄中建立這兩個群組並新增成員。
- 建立一個可以讀取使用者和群組的服務帳戶。只需要讀取權限。
- 在 Nginx UI 中至少保留一個設有密碼的本機管理員。目錄或提供者不可用時，您需要用它登入。
- 確認 Nginx UI 伺服器可以存取提供者，提供者可以存取目錄。

範例使用 `authentik.example.com`、`nginx-ui.example.com` 和域 `example.com`。

## 1. 將 authentik 連線到目錄 {#_1-connect-authentik-to-the-directory}

在管理介面中開啟 **Directory** > **Federation and Social login**，建立一個來源並選擇 **LDAP Source**。開啟 **Sync users** 和 **Sync groups**。

### Active Directory {#active-directory}

| 欄位 | 值 |
|---|---|
| Server URI | `ldaps://dc1.example.com` |
| TLS Verification Certificate | 域的 CA。留空時不會驗證憑證 |
| Bind CN | `authentik@example.com` |
| Base DN | `DC=example,DC=com` |
| User Property Mappings | 所有以 `authentik default LDAP` 和 `authentik default Active Directory` 開頭的項 |
| Group Property Mappings | `authentik default LDAP Mapping: Name` |
| User object filter | `(&(objectClass=user)(!(objectClass=computer)))` |
| Group object filter | `(objectClass=group)` |
| Lookup using a user attribute | 開啟 |
| Group membership field | `memberOf:1.2.840.113556.1.4.1941:` |
| User membership attribute | `distinguishedName` |
| Object uniqueness field | `objectSid` |

成員欄位中的長數字會讓 Active Directory 解析巢狀群組。因此，如果某個群組是 `nginx-ui-admins` 的成員，該群組中的使用者也會成為管理員。

不要使用帳戶的主要群組（通常是 `Domain Users`）：Active Directory 不會在 `memberOf` 中列出它。

### OpenLDAP {#openldap}

具體的值取決於目錄的結構描述。對於 `groupOfNames` 類的群組（其 `member` 屬性儲存每個使用者的 DN），可以從以下設定開始：

| 欄位 | 值 |
|---|---|
| Server URI | `ldaps://ldap.example.com` |
| Bind CN | `cn=authentik,ou=services,dc=example,dc=com` |
| Base DN | `dc=example,dc=com` |
| User Property Mappings | 所有以 `authentik default LDAP` 和 `authentik default OpenLDAP` 開頭的項 |
| Group Property Mappings | `authentik default OpenLDAP Mapping: cn` |
| User object filter | `(objectClass=inetOrgPerson)` |
| Group object filter | `(objectClass=groupOfNames)` |
| Lookup using a user attribute | 關閉 |
| Group membership field | `member` |
| User membership attribute | `distinguishedName` |
| Object uniqueness field | `entryUUID` |

`posixGroup` 類的群組在 `memberUid` 中列出使用者名稱，請參閱 [authentik 的 LDAP 文件](https://docs.goauthentik.io/users-sources/sources/protocols/ldap/)中關於 `memberUid` 的說明。

### 密碼與已移除的帳戶 {#passwords-and-removed-accounts}

- 在 **Flows and Stages** > **Stages** 中開啟登入流程的密碼階段，確認已選擇 **User database + LDAP password**。這樣 authentik 會向目錄驗證每個密碼。
- 開啟 **Delete Not Found Objects**，這樣從目錄中移除的帳戶也會從 authentik 中消失。

### 檢查結果 {#check-the-result}

在來源的 **Sync** 分頁中執行同步。然後開啟 **Directory** > **Users**，選擇 `nginx-ui-admins` 的一個成員，檢查兩點：

- 使用者名稱符合預期，例如等於 `sAMAccountName`；
- 列出了對應的群組，且名稱與您將要寫入 Nginx UI 設定的名稱完全一致。

兩項都正確後再繼續。後續步驟都依賴群組名稱。

## 2. 在 authentik 中建立應用程式 {#_2-create-the-application-in-authentik}

開啟 **Applications** > **Applications**，選擇 **New Application**。

1. **Application**：命名為 `Nginx UI`。slug（此處為 `nginx-ui`）會成為簽發者 URL 的一部分。
2. **Provider type**：OAuth2/OpenID Connect。
3. **Provider**：
   - 記下 **Client ID** 和 **Client Secret**。
   - 新增 **Redirect URI** `https://nginx-ui.example.com/`，類型為 `Strict`。這是 Nginx UI 的根位址，結尾帶斜線。
   - 選擇一個 **Signing Key**。不選擇時，authentik 會用用戶端密鑰簽署，Nginx UI 會拒絕這種權杖。
   - 在進階設定中，保持 **Include claims in id_token** 開啟。Nginx UI 從 ID 權杖中讀取使用者群組。
   - 保持 **Subject mode** 不變，以後也不要修改：Nginx UI 透過此識別碼識別已建立的使用者。
4. **Bindings**（選用）：以原則引擎模式 `Any` 綁定這兩個群組，這樣 authentik 就會提前拒絕其他人。沒有綁定時，所有 authentik 使用者都可以開啟該應用程式，只由 Nginx UI 拒絕他們。

預設的 `profile` scope 會在 `groups` 宣告中傳送使用者所屬群組的名稱，無需額外的對應。

## 3. 設定 Nginx UI {#_3-configure-nginx-ui}

將以下內容新增到 `app.ini`，然後重新啟動 Nginx UI：

```ini
[oidc]
ClientId       = <client-id>
ClientSecret   = <client-secret>
Endpoint       = https://authentik.example.com/application/o/nginx-ui/
RedirectUri    = https://nginx-ui.example.com/
Identifier     = preferred_username
AutoCreateUser = true
GroupsClaim    = groups
AllowedGroups  = nginx-ui-users
AdminGroups    = nginx-ui-admins
```

- `Endpoint` 必須與 authentik 的簽發者逐字元一致，包括結尾的斜線。
- 使用 `Identifier = preferred_username` 時，Nginx UI 使用者與 authentik 使用者同名。
- 沒有特殊理由時，不要使用 `email` 作為 Identifier：自 2025.10 版本起，authentik 預設將電子郵件地址標記為未驗證，Nginx UI 會拒絕這類地址。

::: warning 使用者名稱必須不可自行修改
您自行新增到 Nginx UI 的使用者按名稱比對。如果使用者能夠修改自己的 authentik 帳戶名，就可以改成其中某個使用者的名稱（例如 `admin`），並以該使用者的身分登入。除非在系統設定中開啟 **Allow users to change username**，authentik 不允許使用者修改使用者名稱。請保持關閉。
:::

各項設定的說明請參閱[首次登入時建立使用者](./config-oidc#creating-users-on-the-first-login)。也可以使用[環境變數](./env)設定。

## 4. 測試登入 {#_4-try-it}

請為每個帳戶使用單獨的無痕視窗，避免受到現有登入狀態的影響。

| 登入帳戶 | 預期結果 |
|---|---|
| `nginx-ui-admins` 的成員 | **管理使用者** 中出現一個角色為管理員的新使用者 |
| `nginx-ui-users` 的成員 | 出現一個角色為唯讀的新使用者 |
| 不屬於任何一個群組的人 | 被拒絕，且不會建立使用者 |
| 使用密碼登入的本機管理員 | 與之前一樣可以登入 |

## 日常使用 {#day-to-day}

| 目錄中的變化 | 在 Nginx UI 中的影響 |
|---|---|
| 帳戶加入某個群組 | authentik 下次同步之後，從下一次登入開始擁有存取權限 |
| 在兩個群組之間移動 | 下次同步後的第一次登入時更改角色 |
| 從兩個群組中移除 | 下次同步後的第一次登入會被拒絕 |
| 修改密碼 | 從下一次登入開始生效 |
| 停用或刪除帳戶 | authentik 獲知後無法再登入。已開啟的 Nginx UI 工作階段會繼續 |

Nginx UI 只在登入時詢問提供者。已開啟的工作階段最長持續 24 小時，存取權杖則持續到過期。**如需立即取消某人的存取權限，請在目錄之外同時在 Nginx UI 中刪除該使用者**：這會結束其工作階段和權杖，之後仍可從資源回收桶復原該使用者。如需將使用者保留在清單中，可改為[停用](./users#disable-a-user)。

在此方案中，第二因素由 authentik 負責，除非開啟 [MFARequiredForSSO](./config-auth#mfarequiredforsso)。

## 已有的使用者 {#users-you-already-have}

此前已存在的使用者會保留密碼和角色。如果名稱與 authentik 使用者名稱一致，此人可以用兩種方式登入，但使用者群組不會改變該使用者的角色。

如需改由使用者群組管理，請刪除該使用者，並在資源回收桶中將其永久刪除，然後讓此人重新登入。新使用者不會保留舊使用者的存取權杖、Passkey 和其他個人設定。請不要對用於應急的本機管理員執行此操作。

## 無法登入時 {#when-it-does-not-work}

| 現象 | 可能的原因 |
|---|---|
| 登入頁沒有 **OIDC 登入** 按鈕 | `ClientId`、`Endpoint` 或 `RedirectUri` 為空，或者 Nginx UI 無法使用該端點。日誌中有具體原因 |
| 日誌提示簽發者 URL 不相符 | `Endpoint` 與簽發者不一致，通常只差結尾的斜線 |
| 日誌提示權杖使用了不支援的演算法 | authentik 提供者中沒有選擇簽署金鑰 |
| authentik 提示重新導向 URI 錯誤 | `RedirectUri` 與 authentik 中的 URI 不一致 |
| 帳戶在群組中，卻提示「Your account is not in a group that may use Nginx UI」 | 群組名稱不一致、更改後來源尚未同步，或 ID 權杖中沒有使用者群組 |
| 「This Nginx UI user was deleted」 | 資源回收桶中的使用者仍佔用其名稱。請[復原](./users#delete-or-recover-a-user)或永久刪除該使用者 |

如需檢視 Nginx UI 收到的內容，可使用 authentik 中提供者的預覽功能，或解碼一個 ID 權杖，尋找 `groups` 和 `preferred_username`。

## 其他提供者 {#other-providers}

任何能夠讀取您的目錄的 OpenID Connect 提供者都可以使用，只要它：

- 使用公開發佈的密鑰簽署 ID 權杖，例如 RS256；
- 將使用者群組放在 **ID 權杖** 中，以字串清單的形式作為頂層宣告。Nginx UI 不讀取 UserInfo 端點；
- 為每個帳戶提供穩定的 `sub`；
- 在用作 Identifier 時，傳送使用者無法自行修改的使用者名稱。

將 `GroupsClaim` 設定為該宣告的名稱，並按提供者傳送的原樣填寫使用者群組。根據提供者的不同，它可能是普通名稱、`/nginx-ui-admins` 這樣的路徑、識別碼，或完整的 DN。在 DN 中，每個逗號都要寫成 `\,`：

```ini
AdminGroups = cn=nginx-ui-admins\,ou=groups\,dc=example\,dc=com
```

如果提供者需要額外的 scope 才會傳送使用者群組，請將其新增到 [Scopes](./config-oidc#scopes)。
