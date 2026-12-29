# Casdoor
本節介紹如何設定 Casdoor 作為 Nginx UI 的身分驗證提供者，該功能由 @Jraaay 貢獻。

Casdoor 是一個強大的、全面的身分認證解決方案，支援 OAuth 2.0、SAML 2.0、LDAP、AD 和多種社交登入方式。透過整合 Casdoor，Nginx UI 可以使用這些登入方式。

請在 `app.ini` 中設定以下選項，或使用[環境變數](./env#casdoor)，然後重新啟動 Nginx UI。Web 介面不顯示這些選項。

```ini
[casdoor]
Endpoint        = https://casdoor.example.com
ExternalUrl     =
ClientId        = <client-id>
ClientSecret    = <client-secret>
CertificatePath = /etc/nginx-ui/casdoor.pem
Organization    = example
Application     = nginx-ui
RedirectUri     = https://nginx-ui.example.com/
```

設定了 `ClientId`、`Application`、`RedirectUri`，以及 `Endpoint` 或 `ExternalUrl` 之一後，登入頁會出現 **SSO 登入** 按鈕。完成登入需要除 `ExternalUrl` 以外的所有選項。

## Endpoint
- 類型：`string`

這是 Casdoor 伺服器的 URL。Nginx UI 在此處用登入授權碼換取權杖，因此請確保 Nginx UI 可以存取此 URL。

## ExternalUrl
- 類型：`string`
- 版本：`>= v2.0.0-beta.42`

這是瀏覽器存取 Casdoor 伺服器時使用的 URL，登入頁會將瀏覽器導向此處。
當 `Endpoint` 是內部位址時請設定此項。未設定時，瀏覽器會被導向 `Endpoint`。

## ClientId
- 類型：`string`

這是 Casdoor 為您的應用程式產生的用戶端 ID。它用於在身分驗證過程中標識您的應用程式。

## ClientSecret
- 類型：`string`

這是 Casdoor 為您的應用程式產生的用戶端密鑰。它是保持您的應用程式安全所必需的。

## CertificatePath
- 類型：`string`

這是 Nginx UI 伺服器上 PEM 憑證的路徑，Casdoor 使用該憑證為您的應用程式簽署權杖。
Nginx UI 用它驗證每個權杖，因此必須是 Casdoor 應用程式中選擇的憑證。

## Organization
- 類型：`string`

這是您在 Casdoor 中設定的組織名稱。Casdoor 將使用此資訊來處理身分驗證請求。

## Application
- 類型：`string`

這是您在 Casdoor 中建立的應用程式名稱。

## RedirectUri
- 類型：`string`

這是使用者在成功登入或授權後重新導向到的 URI。它應與 Casdoor 應用程式設定中的重新導向 URI 一致。

## 帳戶對應 {#account-mapping}

Casdoor 只能登入 Nginx UI 中已存在的使用者，不會自動建立帳戶。
只有當 Casdoor 傳回的存取權杖滿足以下全部條件時，登入才會被接受：

- 由 `CertificatePath` 指定的憑證簽署；
- 是存取權杖，而不是重新整理權杖；
- 包含 Nginx UI 在目前瀏覽器發起登入時傳送的 `nonce`。Casdoor 在每種權杖格式中都會寫入它，因此請不要新增名為 `nonce` 的權杖屬性；
- 受眾（`aud`）等於 `ClientId`，對於共用的 Casdoor 應用程式則等於 `<ClientId>-org-<Organization>`；
- `owner` 宣告等於 `Organization`。其他組織（包括 `built-in`）的使用者即使能登入該 Casdoor 應用程式，也會被拒絕。

因此，登入必須在發起它的瀏覽器中完成，並且不晚於開啟登入頁後五分鐘。升級 Nginx UI 時正在進行的登入會被拒絕一次，從登入頁重新發起即可。

Nginx UI 使用者名稱必須與 Casdoor 使用者名稱（使用者的 `Name`，而不是顯示名稱）一致。使用者名稱所在的宣告取決於應用程式的權杖格式：

| 權杖格式 | 使用者名稱宣告 | 說明 |
|----------|------------|------|
| `JWT`（預設） | `name` | |
| `JWT-Empty` | `name` | |
| `JWT-Standard` | `preferred_username` | `name` 是顯示名稱，不會被使用 |
| `JWT-Custom` | `name` | 需要在權杖欄位中同時選擇 `Owner` 和 `Name`，並且不要新增名為 `owner`、`name` 或 `preferred_username`（不區分大小寫）的權杖屬性或 `Properties` 欄位 |

不包含 `owner` 宣告的權杖會被拒絕，因為無法驗證其所屬組織。

由 [OIDC 建立的使用者](./config-oidc#creating-users-on-the-first-login)只屬於其 OIDC 帳戶，使用相同使用者名稱的 Casdoor 登入會被拒絕。

當登入被拒絕或找不到對應的使用者時，錯誤回應中會包含 `organization`、`resolved_by` 和 `resolved_username`，便於排查對應問題。

::: warning
任何能夠在 `Organization` 中註冊與 Nginx UI 使用者同名的 Casdoor 帳戶的人，都能以該使用者身分登入。請為 Nginx UI 使用的應用程式關閉註冊（以及訪客登入），或者確保每個 Nginx UI 使用者名稱在 Casdoor 中都已被對應的本人佔用。同時請將 `Name` 帳戶項的修改規則保持為 `Admin`（Casdoor 預設值），防止使用者自行修改使用者名稱。
:::
