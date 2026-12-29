# MFA policy and recovery

Nginx UI supports TOTP authenticators and WebAuthn passkeys. A configured, usable
passkey or TOTP enrollment satisfies the MFA requirement. Recovery codes are
one-time backup credentials; save them somewhere outside Nginx UI.

This page is for administrators who decide who needs MFA and who help users that
lost it. To set up your own authenticator, see
[Set up two-factor authentication](./users#set-up-two-factor-authentication).

## Enforcement

**Preference** > **Auth** > **MFA Policy** contains two switches:

- **Require MFA for all users** applies to every account on this instance.
- **Require local MFA for SSO sign-in** also applies local MFA verification and
  required enrollment to OIDC and Casdoor sign-in. It is off by default.
  Users [created by OIDC](./config-oidc#how-created-users-behave) enroll at
  their first sign-in when both switches are on.

You need a second factor on your own account before you can change them. They
correspond to [MFARequired](./config-auth#mfarequired) and
[MFARequiredForSSO](./config-auth#mfarequiredforsso).

## New installations

New installations turn on **Require MFA for all users** by default. This
covers the install wizard, where the switch is on unless you turn it off, and
the first start of a [skip installation](./config-node#skipinstallation)
deployment, when Nginx UI creates the predefined user in a database nobody
has used yet. The first sign-in after
installation goes straight into enrolling a TOTP authenticator (or a passkey,
once [WebAuthn](./config-webauthn) is configured), and shows the recovery codes
once. Accounts created later enroll the same way.

Existing installations are not changed when they upgrade. Their stored setting
stays as it is, and an `app.ini` without the key keeps MFA optional.

To opt out on a new installation, turn the switch off in the install wizard or
set `NGINX_UI_AUTH_MFA_REQUIRED=false` before the first start. The environment
variable is read on every start and overrides `app.ini`, so it also wins over
the wizard switch, and keeps winning after installation: while it is set, a
change in **Preference** > **Auth** > **MFA Policy** lasts only until the next
restart. Remove the variable once the installation is done if you may want to
turn the policy on later. Without it, administrators with a verified factor can
change the setting there. The demo leaves the setting unchanged, because
enrollment is refused there.

A skip installation deployment without a persistent volume for its database
and `app.ini` starts as a new installation on every start, so it asks for
enrollment again each time. Persist `/etc/nginx-ui`, or set the opt-out
variable.

The setting only applies to interactive sign-in. Service tokens, MCP clients
and node credentials between cluster nodes keep working without MFA. Scripts
that sign in with a password on a fresh installation now receive the
enrollment step instead of a token: use an
[access token](./cli#create-an-access-token) or set the opt-out variable.

While MFA is optional, an account without a second factor sees a reminder
banner with a link to enroll. Administrators also get a link to this setting.
Each user can dismiss it in their browser. Step-up verification for sensitive
operations only applies to accounts that have a usable factor. A verification is
valid for [10 minutes](./config-auth#securesessiontimeoutminutes) by default.

## Per-user requirements

To require MFA for one account, open **Manage Users**, select **MFA Settings**
in the row of the user, turn on **Require MFA for this user** and save. Global
enforcement takes precedence. Removing global enforcement preserves individual
requirements and existing credentials. Policy changes apply at the next sign-in
and do not end existing sessions.

The user list distinguishes policy from enrollment:

| Column | Values |
|---|---|
| **MFA Policy** | **Global enforcement**, **User enforcement** or **Optional** |
| **MFA Enrollment** | **Enrolled**, **Not enrolled**, or **Pending enrollment** for a required account without a usable factor |

After primary authentication, a user with a pending enrollment receives a
browser-bound enrollment session valid for ten minutes. It cannot access
management APIs, terminals, or WebSockets. Completing MFA enrollment or
verification issues the normal login credentials.

Accounts with management access must verify their own MFA before changing MFA
policies or resetting another account. Service tokens and node credentials
cannot perform these operations. Neither can [read-only users](./user-roles),
who manage only their own authenticators.

## Changing authenticators

Users can disable optional MFA in **User Profile** > **2FA Settings**. Enforced
accounts cannot remove their last usable factor. To replace TOTP, verify the new
authenticator before the old secret is replaced. Failed or cancelled enrollment
leaves the old authenticator active. Save the newly generated recovery codes;
they replace the previous codes. Removing the last factor also deletes the
recovery codes.

## Resetting lost credentials

In **Manage Users**, select **MFA Settings** in the row of the user, then
**Reset MFA**. This removes TOTP, all passkeys, and recovery codes, revokes login
and short tokens, invalidates pre-authentication and sensitive-operation
sessions, and closes interactive WebSocket connections. The user's MFA policy is
preserved. Required accounts must enroll again at their next sign-in.

If the only administrator loses every factor and recovery code, for example
right after a new installation, run this command on the host using the
configuration of the affected instance:

```sh
nginx-ui --config /path/to/app.ini reset-mfa --username admin
```

In Docker, run it in the container:

```sh
docker exec -it <nginx-ui-container> nginx-ui --config /etc/nginx-ui/app.ini reset-mfa --username admin
```

This command requires local access to the instance configuration and database.
It does not change the password, account status, or enforcement policy. Other
running processes detect the changed credential version and close existing
WebSocket connections within approximately one second. Authentication
credentials are excluded from HTTP audit payloads.

## Related

- [Users and sign-in](./users)
- [WebAuthn settings](./config-webauthn)
- [Reset the initial user password](./reset-password)
