# Webauthn

Webauthn 是一種用於安全身分驗證的網路標準。它允許使用者使用生物辨識、行動裝置和 FIDO 安全金鑰登入網站。

Webauthn 是一種無密碼的身分驗證方法，提供了比傳統密碼更安全、易用的替代方案。

從 `v2.0.0-beta.34` 版本開始，Nginx UI 支援將 Webauthn Passkey 作為登入和雙因素驗證（2FA）方法。完成本頁的設定後，每個使用者需自行新增 Passkey，請參閱 [Passkey](./users#passkeys)。

## Passkey

Passkey 是使用觸控、臉部辨識、裝置密碼或 PIN 驗證您身分的 Webauthn 憑證。它們可用作密碼替代品或作為 2FA 方法。

## 設定 {#configurations}

為確保安全性，不能透過 UI 新增 Webauthn 設定。

請在 app.ini 設定檔中手動新增以下內容，或使用[環境變數](./env#webauthn)，然後重新啟動 Nginx UI。只有三個選項都已設定時，Passkey 才可用。

```ini
[webauthn]
RPDisplayName = Nginx UI
RPID          = nginx-ui.example.com
RPOrigins     = https://nginx-ui.example.com
```

### RPDisplayName

- 類型：`string`

用於在註冊新憑證時設定依賴方（RP）的顯示名稱。

### RPID

- 類型：`string`

用於在註冊新憑證時設定依賴方（RP）的 ID。請使用 Nginx UI 的網域名稱，不含通訊協定和連接埠。

::: warning
Passkey 與此 ID 綁定。修改後，現有的 Passkey 將無法使用，使用者需要重新註冊。
:::

### RPOrigins

- 類型：`[]string`

用於設定依賴方（RP）的來源（origins）。請列出您在瀏覽器中開啟 Nginx UI 所用的每個位址，包含通訊協定；使用非預設連接埠時還要包含連接埠，例如 `https://nginx-ui.example.com:8443`。多個位址用逗號分隔。

重新啟動後，開啟 **用戶資料** 並點選 **新增通行金鑰**。

由於某些瀏覽器的安全性原則，除非在 `localhost` 上執行，否則無法在非 HTTPS 網站上使用 Passkey。

## 詳細說明 {#detail}

1. **使用 Passkey 的自動 2FA：**

   當您使用 Passkey 登入時，所有後續需要 2FA 的操作將自動使用 Passkey。這意味著您無需在 2FA 對話方塊中手動點選 **使用通行金鑰認證**。

2. **刪除 Passkey：**

   如果您使用 Passkey 登入後，在 **用戶資料** > **多重要素驗證設定** 中將其刪除，它將不再用於後續的 2FA 驗證，改為使用其他 Passkey 或基於時間的一次性密碼（TOTP）。如果兩者都沒有，則不會觸發 2FA。[強制啟用](./mfa#enforcement) MFA 時，無法刪除最後一種驗證方式。

3. **新增新 Passkey：**

   如果您在未使用 Passkey 的情況下登入，然後在 **用戶資料** > **多重要素驗證設定** 中新增新的 Passkey，那麼在目前工作階段中，新增的 Passkey 將優先用於後續所有的 2FA 驗證。
