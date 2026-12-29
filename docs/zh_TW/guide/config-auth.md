# Auth
從 v2.0.0-beta.26 版本開始，您可以在設定檔的 `auth` 部分設定登入保護選項。

`IPWhiteList` 和 `TrustedProxies` 只能在 `app.ini` 中或透過[環境變數](./env#auth)設定。管理員還可以在 **偏好設定** > **身份驗證** 中修改 `BanThresholdMinutes`、`MaxAttempts`、`MFARequired` 和 `MFARequiredForSSO`。

## IPWhiteList
- 類型：`string`
- 範例：`10.0.0.1` 或 `192.168.1.0/24`

```ini
[auth]
IPWhiteList = 10.0.0.1
IPWhiteList = 192.168.1.0/24
IPWhiteList = 2001:db8:1234::/48
```

預設情況下，如果您沒有設定 `IPWhiteList`，所有 IP 位址都允許存取 Nginx UI。

一旦您設定了 `IPWhiteList`，只有來自清單中的 IP 位址以及 `127.0.0.1` 和 `::1` 的使用者可以存取 Nginx UI，
其他人將收到 `403 Forbidden` 錯誤。

每一項可以是 IPv4 或 IPv6 位址，也可以是 CIDR 網段。如果想限制誰能開啟登入頁，請參閱
[限制對 Nginx UI 的存取](./nginx-proxy-example#restrict-access-to-nginx-ui)。

## TrustedProxies
- 類型：`string`
- 版本：`>= v2.6.0`
- 範例：`127.0.0.1`

```ini
[auth]
TrustedProxies = 127.0.0.1
TrustedProxies = ::1
TrustedProxies = 10.0.0.0/8
```

`TrustedProxies` 決定哪些直接連線的代理 IP 位址或 CIDR 網段可以提供 `X-Forwarded-For` 和 `X-Real-IP`。
Nginx UI 不在反向代理之後時請留空。官方 Docker 映像只會自動信任其內建的迴路 Nginx 代理。
自訂反向代理必須明確列出，修改此設定後需要重新啟動應用程式。切勿使用 `0.0.0.0/0` 或 `::/0`。
`[server]` 部分中 `TrustedProxies` 的項目同樣有效。

## BanThresholdMinutes
- 類型：`int`
- 預設值：`10`

統計同一 IP 位址登入失敗次數的時間視窗長度，單位為分鐘。視窗從第一次失敗開始。當該位址的失敗次數達到
`MaxAttempts` 時，會被禁止登入，直到視窗結束。使用預設值時，即第一次失敗後的 10 分鐘。登入成功會歸零計數。

## MaxAttempts
- 類型：`int`
- 預設值：`10`

同一 IP 位址在 `BanThresholdMinutes` 內登入失敗多少次後會被封鎖。該限制針對 IP 位址，而不是使用者名稱。
如需提前解除封鎖，請參閱[解除對 IP 位址的封鎖](./users#unblock-an-address)。

這兩項設定也限制已登入的帳戶在確認受保護操作時輸入錯誤 TOTP 驗證碼或復原代碼的次數。該限制按帳戶計算。

## SecureSessionTimeoutMinutes
- 類型：`int`
- 預設值：`10`
- 版本：`>= v2.6.0`

一次成功的 TOTP 或 Passkey 驗證可以授權受保護操作多少分鐘。此設定不影響普通登入工作階段的有效期。
該值必須為正數；缺少、為零或為負數時使用預設的 10 分鐘。

## MFARequired
- 類型：`bool`
- 預設值：`false`，新安裝的實例會儲存為 `true`
- 版本：`>= v2.9.0`
- 環境變數：`NGINX_UI_AUTH_MFA_REQUIRED`

要求每個帳戶在下次登入時使用 TOTP 或可用的 Passkey。已有工作階段不受影響。關閉此全域設定後，
針對個別帳戶的 MFA 要求仍然有效。

安裝精靈，以及在未使用過的資料庫中建立[預先定義使用者](./env#predefined-user)的跳過安裝模式部署，會開啟此項，除非設定了
`NGINX_UI_AUTH_MFA_REQUIRED=false` 或在安裝精靈中關閉了開關。在預先設定的 `app.ini` 中寫入
`MFARequired = false` 不能關閉此項，因為 Nginx UI 首次啟動時會儲存所有設定項；請使用環境變數。已有實例升級後保持原值。詳見 [MFA 政策與復原](./mfa#new-installations)。

## MFARequiredForSSO
- 類型：`bool`
- 預設值：`false`
- 版本：`>= v2.9.0`
- 環境變數：`NGINX_UI_AUTH_MFA_REQUIRED_FOR_SSO`

開啟後，OIDC 和 Casdoor 登入也需要本機 MFA：已綁定的帳戶需要驗證，需要 MFA 的帳戶需要先完成綁定。請參閱 [MFA 政策與復原](./mfa)。
