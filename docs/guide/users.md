# Users and sign-in

Add accounts for the people who use this Nginx UI instance, protect your own account with a second factor, and create access tokens for scripts. User management is in **Manage Users**, your own account is in **User Profile**, and tokens are in **Preference** > **Access Tokens**.

Only administrators can change other users. A read-only user sees the user list and manages their own account, see [User roles](./user-roles).

## Add a user

1. Open **Manage Users** and select **Add**.
2. Enter a **Username** of up to 255 characters. It must not be in use.
3. Enter a **Password** of up to 72 characters, or generate one. Do not start or end it with a space: the sign-in page removes these spaces, so the password would be refused.
4. Choose the **Role**: **Administrator** or **Read-only**.
5. Optional: turn on **Require MFA for this user**. You need a second factor on your own account to do this.
6. Select **Save**.

If a [policy](./mfa#enforcement) requires MFA, the list shows the user as **Pending enrollment** until they set up a second factor at their first sign-in.

Accounts from an identity provider can be created at their first sign-in instead, see [Creating users on the first login](./config-oidc#creating-users-on-the-first-login).

## Change a user

Select **Edit** in the row of the user.

| Change | Effect |
|---|---|
| **Username** | The user signs in with the new name. Casdoor, and OIDC for users you added yourself, find the user by this name |
| **Password** | All sessions of the user end. Leave the field blank to keep the password |
| **Role** | Applies at once, also to open sessions, see [Changing a role](./user-roles#changing-a-role) |

**MFA Settings** in the same row sets the MFA requirement of one user and resets a lost second factor, see [Resetting lost credentials](./mfa#resetting-lost-credentials).

## Delete or recover a user

1. Select **Delete** in the row of the user and confirm. Their sessions end, and the access tokens they created are revoked.
2. To bring the user back, open **Trash** and select **Restore**. The password and second factors are kept. The access tokens stay revoked.
3. To remove the user for good, select **Delete Permanently** in **Trash**.

The initial user (ID 1) cannot be deleted, and at least one enabled administrator must remain.

::: tip
Deleting a user to the trash is the quickest way to lock someone out from the web interface, and you can undo it. This also works for users who sign in through single sign-on.
:::

## Disable a user

A disabled user cannot sign in. Their sessions end, and the access tokens they created are revoked for good. Unlike a deleted user, they stay in the user list.

The web interface has no control for this. Send `"status": false` to the API with the session of an administrator; access tokens are refused:

```bash
curl -X POST https://nginx-ui.example.com/api/users/3 \
  -H "Authorization: Bearer $SESSION_TOKEN" \
  -H "X-Secure-Session-ID: $SECURE_SESSION_ID" \
  -H "Content-Type: application/json" \
  -d '{"status": false}'
```

Both values are request headers that your browser sends to `/api`; copy them from its developer tools. The second one is needed only if your account has a second factor, and exists once you signed in or confirmed an action with that factor. Send `"status": true` to enable the user again.

## Manage your own account

Open **User Profile**.

- **Personal Information**: change your username and select **Update Profile**. Read-only users cannot change it.
- **Security Settings**: enter the current and the new password, then select **Update Password**. All your sessions end, and you sign in again with the new password.

If your account has a second factor, Nginx UI asks for it before it saves these changes.

## Set up two-factor authentication

All of this is under **2FA Settings** in **User Profile**. Enrolling asks for your current password.

### Authenticator app (TOTP)

1. Select **Enable TOTP**.
2. Scan the QR code with an authenticator app, or copy the secret into it.
3. Enter your **Current Password**, then the six-digit code from the app.
4. Save the recovery codes that appear. See [Recovery codes](#recovery-codes).

**Replace TOTP** moves to another app or phone. The old one works until the new code is verified.

### Passkeys

An administrator has to configure [WebAuthn](./config-webauthn) once before anyone can add a passkey.

1. Select **Add a passkey**.
2. Enter a **Name** and your **Current Password**, then confirm.
3. Follow the dialog of the browser within 30 seconds.

A passkey replaces the password at sign-in and also confirms sensitive operations. If it is your only second factor, generate [recovery codes](#recovery-codes) as well: the sign-in page asks for one when the passkey cannot be used. You can also set up an authenticator app, or register a second passkey on another device.

### Recovery codes

A recovery code replaces the TOTP code or the passkey once when you do not have your authenticator. There are 16 codes.

- **View Recovery Codes** shows them again; used codes are struck through.
- **Generate New Recovery Codes** replaces all of them. The old codes stop working.

Keep them outside Nginx UI, for example in a password manager.

## Create an access token

Access tokens let the [command line](./cli), scripts and [MCP clients](./mcp) use Nginx UI without your password.

1. Open **Preference** > **Access Tokens** and select **Create Token**.
2. Enter a **Name** and select the **Scopes**.
3. Set **Expires At**. Without it, the token never expires.
4. Select **Create**, copy the token, then select **I have saved the token**. It is not shown again.

| Scope | Allows |
|---|---|
| **Management API: Read** (`api:read`) | Read through the management API, with stored secrets hidden |
| **Management API: Write** (`api:write`) | Change resources and control Nginx. Includes read access |
| **MCP: Read** (`mcp:read`) | Use read-only MCP tools |
| **MCP: Write** (`mcp:write`) | Use MCP tools that change something. Includes MCP read access |

API and MCP scopes are independent of each other. Read-only users can only choose the two read scopes. The exact limits are in [Command Line Interface](./cli#create-an-access-token).

Use **Rotate token** to replace the secret of a token and keep its name, scopes and expiration date. Use **Revoke token** to end it for good. Both take effect at once. Administrators see the tokens of all users, everyone else only their own. A token ends when its creator is deleted or disabled.

## Choose how people sign in

| Method | Button on the sign-in page | Set up in |
|---|---|---|
| Password, with TOTP or a passkey as second factor | **Login** | **Manage Users** |
| Passkey alone | **Sign in with a passkey** | [WebAuthn](./config-webauthn), then each user's profile |
| OpenID Connect | **OIDC Login** | [OIDC](./config-oidc) |
| LDAP or Active Directory, through an OIDC provider | **OIDC Login** | [LDAP and Active Directory](./ldap-through-oidc) |
| Casdoor | **SSO Login** | [Casdoor](./config-casdoor) |

A button appears only when its method is configured. A session lasts up to 24 hours. Keep at least one administrator with a password, so that you can sign in when an identity provider is down.

## Unblock an address

After 10 failed attempts within 10 minutes, Nginx UI refuses sign-ins with a password or a second-factor code from that IP address until the 10 minutes, counted from the first failure, are over. Change the limits under **Preference** > **Auth** > **Throttle**.

To lift a block early:

1. Open **Preference** > **Auth** from another address, or with a session that is still open.
2. Find the address under **Banned IPs** and select **Remove**.

If everyone is blocked together, Nginx UI probably sees the address of your reverse proxy instead of the clients. Add the proxy to [TrustedProxies](./config-auth#trustedproxies).

## Troubleshooting

| Symptom | What to do |
|---|---|
| Forgotten password | An administrator sets a new one in **Manage Users**. For the initial user, run [`reset-password`](./reset-password) on the server |
| Lost authenticator | Use a recovery code. Without one, an administrator selects **MFA Settings** > **Reset MFA** |
| Lost passkey, and no authenticator app | Sign in with your password, dismiss the dialog of the browser and enter a recovery code. Without one, an administrator selects **MFA Settings** > **Reset MFA** |
| The only administrator lost every factor | Run [`reset-mfa`](./mfa#resetting-lost-credentials) on the server |
| "Session not found" while adding a passkey | The 30 seconds were over. Start again |
| "WebAuthn settings are not configured" at sign-in | The account uses a passkey, but the [WebAuthn](./config-webauthn) settings are missing. Restore them, or reset the MFA of the user |
| "This account can only sign in through single sign-on" | The user was created by OIDC and has no password. Sign in with **OIDC Login** |
| "At least one enabled administrator must remain" | Make another user an administrator first |

## Related

- [User roles](./user-roles)
- [MFA policy and recovery](./mfa)
- [Auth settings](./config-auth)
- [Command Line Interface](./cli)
