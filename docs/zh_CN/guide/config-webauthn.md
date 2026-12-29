# Webauthn

Webauthn 是一种用于安全身份验证的网络标准。它允许用户使用生物识别、移动设备和 FIDO 安全密钥登录网站。

Webauthn 是一种无密码的身份验证方法，提供了比传统密码更安全、易用的替代方案。

从 `v2.0.0-beta.34` 版本开始，Nginx UI 支持将 Webauthn Passkey 作为登录和双因素认证（2FA）方法。完成本页的配置后，每个用户需自行添加 Passkey，参阅 [Passkey](./users#passkeys)。

## Passkey

Passkey 是使用触摸、面部识别、设备密码或 PIN 验证您身份的 Webauthn 凭证。它们可用作密码替代品或作为 2FA 方法。

## 配置 {#configurations}

为确保安全性，不能通过 UI 添加 Webauthn 配置。

请在 app.ini 配置文件中手动添加以下内容，或使用[环境变量](./env#webauthn)，然后重新启动 Nginx UI。只有三个选项都已设置时，Passkey 才可用。

```ini
[webauthn]
RPDisplayName = Nginx UI
RPID          = nginx-ui.example.com
RPOrigins     = https://nginx-ui.example.com
```

### RPDisplayName

- 类型：`string`

用于在注册新凭证时设置依赖方（RP）的显示名称。

### RPID

- 类型：`string`

用于在注册新凭证时设置依赖方（RP）的 ID。请使用 Nginx UI 的域名，不含协议和端口。

::: warning
Passkey 与此 ID 绑定。修改后，现有的 Passkey 将无法使用，用户需要重新注册。
:::

### RPOrigins

- 类型：`[]string`

用于设置依赖方（RP）的来源（origins）。请列出您在浏览器中打开 Nginx UI 所用的每个地址，包含协议；使用非默认端口时还要包含端口，例如 `https://nginx-ui.example.com:8443`。多个地址用逗号分隔。

重启后，打开 **用户资料** 并点击 **添加通行密钥**。

由于某些浏览器的安全策略，除非在 `localhost` 上运行，否则无法在非 HTTPS 网站上使用 Passkey。

## 详细说明 {#detail}

1. **使用 Passkey 的自动 2FA：**

   当您使用 Passkey 登录时，所有后续需要 2FA 的操作将自动使用 Passkey。这意味着您无需在 2FA 对话框中手动点击 **通过 Passkey 认证**。

2. **删除 Passkey：**

   如果您使用 Passkey 登录后，在 **用户资料** > **2FA 设置** 中将其删除，它将不再用于后续的 2FA 验证，改为使用其他 Passkey 或基于时间的一次性密码（TOTP）。如果两者都没有，则不会触发 2FA。[强制启用](./mfa#enforcement) MFA 时，无法删除最后一种验证方式。

3. **添加新 Passkey：**

   如果您在未使用 Passkey 的情况下登录，然后在 **用户资料** > **2FA 设置** 中添加新的 Passkey，那么在当前会话中，新增的 Passkey 将优先用于后续所有的 2FA 验证。
