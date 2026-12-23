# Auth
從 v2.0.0-beta.26 版本開始，您可以在設定檔的 `auth` 部分設定授權選項。

## IPWhiteList
- 類型：`string`
- 範例：`10.0.0.1` 或 `192.168.1.0/24`

```ini
[auth]
IPWhiteList = 10.0.0.1
IPWhiteList = 192.168.1.0/24
IPWhiteList = 2001:db8:1234::/48
```

預設情況下，如果您沒有設定 IPWhiteList，所有 IP 地址都允許存取 Nginx UI。
一旦您設定了 IPWhiteList，只有列表中和 `127.0.0.1` 的 IP 地址的使用者可以存取 Nginx UI，
其他人將收到 `403 Forbidden` 錯誤。

每一項可以是 IPv4 或 IPv6 位址，也可以是 CIDR 網段。如果想限制誰能開啟登入頁，請參閱
[限制對 Nginx UI 的存取](./nginx-proxy-example.md#限制對-nginx-ui-的存取)。

## BanThresholdMinutes
- Type: `int`
- Default: `10`

預設情況下，如果使用者在 10 分鐘內登入失敗 10 次，使用者將被禁止登入 10 分鐘。

## MaxAttempts
- Type: `int`
- Default: `10`

預設情況下，如果使用者在 10 分鐘內登入失敗 10 次，使用者將被禁止登入 10 分鐘。

## MFARequired
- 類型：`bool`
- 預設值：`false`，新安裝的實例會儲存為 `true`
- 環境變數：`NGINX_UI_AUTH_MFA_REQUIRED`

要求每個帳戶在下次登入時使用 TOTP 或可用的通行金鑰。現有工作階段不受影響。關閉此全域設定後，
針對個別帳戶的 MFA 要求仍然有效。

安裝精靈，以及在未使用過的資料庫中建立預定義使用者的跳過安裝模式部署，會開啟此項，除非設定了
`NGINX_UI_AUTH_MFA_REQUIRED=false` 或在安裝精靈中關閉了開關。在預先準備的 `app.ini` 中寫入
`MFARequired = false` 無法關閉此項，因為 Nginx UI 首次啟動時會儲存所有設定項；請使用環境變數。現有實例升級後保持原值。詳見 [MFA 政策與復原](/guide/mfa#new-installations)（英文）。

## MFARequiredForSSO
- 類型：`bool`
- 預設值：`false`
- 環境變數：`NGINX_UI_AUTH_MFA_REQUIRED_FOR_SSO`

開啟後，OIDC 與 Casdoor 登入也需要本機 MFA：已綁定的帳戶需要驗證，需要 MFA 的帳戶需要先完成綁定。
