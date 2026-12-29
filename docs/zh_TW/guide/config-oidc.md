# OIDC（OpenID Connect）

本節介紹如何將 OpenID Connect 身分提供者（例如 Microsoft Entra ID）設定為 Nginx UI 的登入來源。

登入透過身分提供者的授權碼流程完成。Nginx UI 將瀏覽器導向提供者，提供者帶著一次性授權碼重新導向回 `/api/oidc_callback`，Nginx UI 再用該授權碼換取權杖，以識別使用者。

如需使用 LDAP 或 Active Directory 的帳戶，請參閱 [LDAP 與 Active Directory](./ldap-through-oidc)。

OIDC 登入自 `v2.3.3` 起提供。請在 `app.ini` 的 `[oidc]` 部分設定以下選項，或使用本頁結尾列出的[環境變數](#entra-id-example)，然後重新啟動 Nginx UI。Web 介面不顯示這些選項。設定了 `Endpoint`、`ClientId` 和 `RedirectUri` 後，登入頁會出現 **OIDC 登入** 按鈕；完成登入還需要 `ClientSecret`。

登入必須在發起它的瀏覽器中完成，並且不晚於開啟登入頁後五分鐘。Nginx UI 在該瀏覽器的 Cookie 中儲存一個密鑰，並向提供者傳送由它派生的值：

- `nonce`：提供者必須在 ID 權杖中原樣傳回。OpenID Connect 要求每個提供者都這樣做。缺少 `nonce`，或 `nonce` 屬於另一次登入時，登入會被拒絕。
- PKCE 質詢（`S256`）：當提供者在 `/.well-known/openid-configuration` 的 `code_challenge_methods_supported` 中列出 `S256` 時傳送。其他提供者不使用 PKCE 也能正常工作，此時僅由 `nonce` 將登入與瀏覽器綁定。

這些都無需設定。升級 Nginx UI 時正在進行的登入會被拒絕一次，從登入頁重新發起即可。

## Endpoint
- 類型：`string`

OpenID Connect 提供者的簽發者 URL，例如 `https://login.microsoftonline.com/<tenant-id>/v2.0`。
Nginx UI 從此 URL 取得提供者的 `/.well-known/openid-configuration`，因此伺服器必須能夠存取它。如果在 **偏好設定** > **HTTP** 中設定了 **HTTP 代理**，這些請求會經由該代理。

## ClientId
- 類型：`string`

在提供者處註冊的應用程式（用戶端）ID。

## ClientSecret
- 類型：`string`

應用程式（用戶端）密鑰。請妥善保密。

## RedirectUri
- 類型：`string`

登入後提供者重新導向到的 URL，例如 `https://nginx-ui.example.com/`。
它必須與在提供者處註冊的某個重新導向 URI 一致。

請將它指向 Nginx UI 的根位址：提供者將瀏覽器帶回介面，再由登入頁將 code 和 state 提交到 `/api/oidc_callback`。

也可以使用 API 路徑，例如 `https://nginx-ui.example.com/api/oidc_callback`，結尾不帶斜線。此時 Nginx UI 會先完成登入，再將瀏覽器導向登入頁。

## Scopes
- 類型：`string`

以空格分隔的請求 scope。留空時，Nginx UI 請求 `openid profile email`。
設定後，該值會完全取代預設值，因此請自行包含 `openid`（如果用作 Identifier 的宣告需要，還要包含 `email` 或 `profile`），例如 `openid profile email`。

## Identifier
- 類型：`string`

ID 權杖中的一個宣告，其值必須等於 Nginx UI 使用者名稱，例如 `sub`、`email`、`preferred_username`、`oid` 或 `upn`。
該使用者必須已存在於 Nginx UI 中，除非您允許 OIDC [建立使用者](#creating-users-on-the-first-login)。
Nginx UI 使用者名稱最長 255 個字元，因此可以容納完整的電子郵件地址或 UPN。

設定了 Identifier 時，只使用該宣告。如果該宣告缺少、不是字串或為空，登入會被拒絕，錯誤資訊會指出該宣告；不會回退到其他宣告。

Identifier 為空時，Nginx UI 按以下順序使用第一個存在的宣告：

1. `email`，僅當提供者將其標記為已驗證時（見下文）
2. `sub`

Nginx UI 從不使用 `name` 等顯示名稱宣告，`preferred_username` 也只在您明確設定時使用，因為許多提供者允許使用者自行選擇或修改它。只有當提供者保證 `preferred_username` 唯一且由提供者控制時，才應使用它。

只要使用者是由 `email` 宣告確定的（無論是設定為 Identifier，還是預設選中），提供者就必須同時傳送值為 `true` 的 `email_verified`（也接受字串 `"true"`），否則登入會被拒絕。如果 `email` 存在但未驗證，而您希望按 `sub` 比對，請將 Identifier 設定為 `sub`。

登入被拒絕或找不到對應的使用者時，錯誤回應中會包含 `identifier`、`resolved_by` 和 `resolved_username`，便於排查對應問題。

## TrustUnverifiedEmail
- 類型：`bool`
- 預設值：`false`
- 版本：`>= v2.9.5`

即使提供者沒有傳送 `email_verified=true`，也接受 `email` 宣告作為識別碼。
有些提供者（例如 Microsoft Entra ID）從不傳送 `email_verified`。對於這類提供者，建議使用 `sub`、`oid` 或 `preferred_username` 等穩定的宣告。
只有在確定提供者不允許使用者設定不屬於自己的電子郵件地址時，才應啟用此選項：任何人只要能讓提供者簽發帶有相符的 `email` 值的權杖，就能以該 Nginx UI 使用者的身分登入。

## 首次登入時建立使用者 {#creating-users-on-the-first-login}

預設情況下，管理員需要先新增每個使用者，使用者才能登入。使用以下設定後，Nginx UI 會在提供者帳戶首次登入時自行建立使用者。此功能自 `v3.3.0` 起提供。

```ini
[oidc]
AutoCreateUser = true
GroupsClaim    = groups
AllowedGroups  = nginx-ui-users
AdminGroups    = nginx-ui-admins
```

`nginx-ui-admins` 的成員成為管理員，`nginx-ui-users` 的成員成為[唯讀使用者](./user-roles)，其他人都會被拒絕。

::: warning
管理員可以修改 Nginx 設定，並在宿主機上開啟終端。請只在 `AdminGroups` 中列出其成員可以擁有這些權限的群組。唯讀使用者仍能看到完整的設定。
:::

### AutoCreateUser
- 類型：`bool`
- 預設值：`false`

當被允許的帳戶登入且沒有相符的使用者時，建立本機使用者。
`AllowedGroups` 和 `AdminGroups` 都為空時，此選項不生效，否則提供者中的所有人都會取得帳戶。

### GroupsClaim
- 類型：`string`
- 預設值：`groups`

ID 權杖中列出帳戶所屬使用者群組的宣告。它必須是頂層宣告，值為字串或字串清單；不會讀取 UserInfo 端點。許多提供者需要您新增 scope 或宣告對應後才會傳送它，此時可能還需要將該 scope 新增到 [Scopes](#scopes)。

### AllowedGroups
- 類型：`string`，以逗號分隔

```ini
[oidc]
AllowedGroups = nginx-ui-users, web-team
```

其成員可以取得使用者的群組。比對其中一個群組即可。名稱必須完全一致，區分大小寫。名稱中的逗號寫作 `\,`，例如 `cn=nginx\,ou=groups\,dc=example\,dc=com`。

### AdminGroups
- 類型：`string`，以逗號分隔

其成員為管理員的群組，寫法與 `AllowedGroups` 相同。無需在 `AllowedGroups` 中重複列出。

- 設定了 `AdminGroups` 時，以這種方式建立的每個使用者，其角色在 **每次登入** 時都由使用者群組決定。在管理使用者中更改的角色只保持到下次登入。
- 登入時更改的角色會立即套用於該使用者的所有工作階段。在兩次登入之間，Nginx UI 不會詢問提供者，因此退出該群組的帳戶在下次登入之前仍是管理員；工作階段最長持續 24 小時。如需立即生效，請在 Nginx UI 中更改角色，或[停用](./users#disable-a-user)、刪除該使用者。
- 沒有設定 `AdminGroups` 時，建立的使用者為唯讀。管理員可以在管理使用者中更改角色，更改後會保持不變。
- 最後一個已啟用的管理員即使退出該群組也會保留角色，日誌中會有說明。但這並不保證能夠登入：如果該使用者由 OIDC 建立，並且退出了 **所有** 群組，或者提供者不再傳送使用者群組，其下一次 OIDC 登入會被拒絕。除非有管理員為其設定過密碼，否則可能沒有人能以管理員身分登入。[`reset-password`](./reset-password) 命令可以還原實例。為避免這種情況，請保留一個使用密碼登入的管理員。

### 所建立使用者的行為 {#how-created-users-behave}

- **只屬於一個提供者帳戶。** Nginx UI 會將簽發者和 `sub` 宣告與使用者一起儲存。即使另一個帳戶之後取得了相同的使用者名稱，也無法登入該使用者。如果使用者名稱在提供者處發生變化，該帳戶仍使用原來的 Nginx UI 使用者和舊名稱。
- **每次登入都會檢查使用者群組。** 帳戶退出所有這些群組後，下一次登入會被拒絕。關閉 `AutoCreateUser` 後也是如此，因此只要這類使用者還存在，就請保留使用者群組設定。已開啟的工作階段最長持續 24 小時，存取權杖持續到過期；如需立即結束兩者，請在 Nginx UI 中[停用](./users#disable-a-user)或刪除該使用者。
- **沒有密碼。** 密碼登入會被拒絕，僅使用 Passkey 登入也會被拒絕。使用者也無法自行設定密碼；管理員可以在管理使用者中設定密碼，之後這兩種方式都可以使用。`reset-password` 命令只影響初始使用者。
- **MFA** 與其他 OIDC 登入相同：要求 MFA 且開啟了 [MFARequiredForSSO](./config-auth#mfarequiredforsso) 時，首次登入會直接進入第二因素的綁定流程。未開啟時，由提供者負責 MFA。從用戶資料頁面綁定時需要輸入目前密碼，因此需要管理員先設定密碼。

### 已存在的使用者 {#users-that-already-exist}

- 管理員新增的使用者與之前一樣工作：按使用者名稱比對，使用者群組設定（包括 `AdminGroups`）對其不生效。
- 被停用的使用者保持停用狀態，登入會被拒絕。
- 被刪除的使用者保持刪除狀態，不會以其名稱建立新使用者。請從資源回收桶復原該使用者，或將其永久刪除，讓該帳戶以新使用者重新開始。
- 名稱與現有使用者僅大小寫不同、開頭或結尾有空格、包含不可見字元或超過 255 個字元時，不會建立使用者。
- 不會根據未驗證的電子郵件地址建立使用者，即使開啟了 `TrustUnverifiedEmail`。這種情況請使用其他 [Identifier](#identifier)。

如果更換提供者，或其簽發者 URL 發生變化，已建立的使用者將不再相符。請將其永久刪除，以便在下次登入時建立新使用者。

## Entra ID 範例 {#entra-id-example}

```ini
[oidc]
ClientId     = <application-id>
ClientSecret = <client-secret>
Endpoint     = https://login.microsoftonline.com/<tenant-id>/v2.0
RedirectUri  = https://nginx-ui.example.com/
Scopes       = openid profile email
Identifier   = preferred_username
```

在單租戶 Entra ID 應用程式中，`preferred_username` 通常是使用者主體名稱（例如 `alice@example.com`）。Microsoft 的文件說明它可能發生變化，因此只有在 UPN 的更改由租戶管理員控制時才應使用；`oid` 是不可變的替代選項。
Entra ID 不傳送 `email_verified`，因此除非同時設定 `TrustUnverifiedEmail = true`，否則 `Identifier = email` 會被拒絕；啟用之前請先瞭解 [TrustUnverifiedEmail](#trustunverifiedemail) 的風險。

請在 Entra ID 應用程式註冊中註冊重新導向 URI（Authentication > Redirect URI，Web 平台）。
Entra ID 的授權碼很長（約 1300 個字元）。Nginx UI 接受任意長度的授權碼，因此不會出現截斷或「Missing code or state」錯誤。

以上選項也可以使用環境變數設定：`NGINX_UI_OIDC_ENDPOINT`、`NGINX_UI_OIDC_CLIENT_ID`、`NGINX_UI_OIDC_CLIENT_SECRET`、`NGINX_UI_OIDC_REDIRECT_URI`、`NGINX_UI_OIDC_SCOPES`、`NGINX_UI_OIDC_IDENTIFIER`、`NGINX_UI_OIDC_TRUST_UNVERIFIED_EMAIL`、`NGINX_UI_OIDC_AUTO_CREATE_USER`、`NGINX_UI_OIDC_GROUPS_CLAIM`、`NGINX_UI_OIDC_ALLOWED_GROUPS`、`NGINX_UI_OIDC_ADMIN_GROUPS`。
