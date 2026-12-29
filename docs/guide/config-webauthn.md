# Webauthn
Webauthn is a web standard for secure authentication. It allows users to log in to websites using biometrics, mobile devices, and FIDO security keys. 
Webauthn is a passwordless authentication method that provides a secure and easy-to-use alternative to passwords.

Since `v2.0.0-beta.34`, Nginx UI has supported Webauthn passkey as a login and 2FA method. Once this page is done, each user adds their own passkeys, see [Passkeys](./users#passkeys).

## Passkey
Passkeys are webauthn credentials that validate your identity using touch, facial recognition, a device password, or a PIN. They can be used as a password replacement or as a 2FA method.

## Configurations
To ensure security, Webauthn configuration cannot be added through the UI.

Please manually configure the following in the app.ini configuration file, or with [environment variables](./env#webauthn), and restart Nginx UI. Passkeys are available only when all three options are set.

```ini
[webauthn]
RPDisplayName = Nginx UI
RPID          = nginx-ui.example.com
RPOrigins     = https://nginx-ui.example.com
```

### RPDisplayName
- Type: `string`

This option is used to set the display name of the relying party (RP) when registering a new credential.

### RPID
- Type: `string`

This option is used to set the ID of the relying party (RP) when registering a new credential. Use the domain name of Nginx UI, without scheme and port.

::: warning
Passkeys are bound to this ID. After you change it, existing passkeys no longer work, and users have to register new ones.
:::

### RPOrigins
- Type: `[]string`

This option is used to set the origins of the relying party (RP). List every address at which you open Nginx UI in the browser, with the scheme, and with the port if it is not the default one, for example `https://nginx-ui.example.com:8443`. Separate several addresses with commas.

After the restart, open **User Profile** and select **Add a passkey**.

Due to the security policies of some browsers, you cannot use passkeys on non-HTTPS websites, except when running on `localhost`.

## Detail
1. **Automatic 2FA with Passkey:**
   When you log in using a passkey, all subsequent actions requiring 2FA will automatically use the passkey. This means you won’t need to manually click “Authenticate with a passkey” in the 2FA dialog box.
2. **Passkey Deletion:**
   If you log in using a passkey and then delete it under **User Profile** > **2FA Settings**, it is no longer used for subsequent 2FA challenges. Another passkey or Time-based One-Time Password (TOTP) is used instead. If you have neither, 2FA is not triggered. When MFA is [required](./mfa#enforcement), you cannot delete your last method.
3. **Adding a New Passkey:**
   If you log in without using a passkey and then add a new passkey under **User Profile** > **2FA Settings**, the newly added passkey will be prioritized for all subsequent 2FA actions during the current session.
