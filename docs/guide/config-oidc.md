# OIDC (OpenID Connect)

This section describes how to configure an OpenID Connect identity provider (for example, Microsoft Entra ID) as a login source for Nginx UI.

Login is done through the IdP's authorization code flow. Nginx UI opens your browser to the provider, the provider redirects back to `/api/oidc_callback` with a one-time authorization code, and Nginx UI exchanges that code for a token to identify the user.

To use accounts from LDAP or Active Directory, see [LDAP and Active Directory](./ldap-through-oidc).

OIDC login is available since `v2.3.3`. Set these options in the `[oidc]` section of `app.ini`, or with the [environment variables](#entra-id-example) listed at the end of this page, and restart Nginx UI. The web interface does not show them. The button **OIDC Login** appears on the login page when `Endpoint`, `ClientId` and `RedirectUri` are set; finishing a login also needs `ClientSecret`.

A login must be finished in the browser that started it, within five minutes of opening the login page. Nginx UI keeps a secret in a cookie of that browser and sends the provider values derived from it:

- a `nonce`, which the provider must return in the ID token. OpenID Connect requires this of every provider. A login without it, or with the one of another login, is refused.
- a PKCE challenge (`S256`), when the provider lists `S256` under `code_challenge_methods_supported` in its `/.well-known/openid-configuration`. Other providers work without PKCE; there the `nonce` alone ties the login to the browser.

Nothing has to be configured for this. A login that was in progress while Nginx UI was upgraded is refused once; start it again from the login page.

## Endpoint
- Type: `string`

The issuer URL of the OpenID Connect provider, for example `https://login.microsoftonline.com/<tenant-id>/v2.0`.
Nginx UI fetches the provider's `/.well-known/openid-configuration` from this URL, so it must be reachable from the server. If **HTTP Proxy** is set under **Preference** > **HTTP**, these requests go through it.

## ClientId
- Type: `string`

The application (client) ID registered with the provider.

## ClientSecret
- Type: `string`

The application (client) secret. Keep it secret.

## RedirectUri
- Type: `string`

The URL the provider redirects to after login, for example `https://nginx-ui.example.com/`.
It must match one of the redirect URIs registered on the provider side.

Point it at the Nginx UI root: the provider sends the browser back to the UI, and the login page then posts the code and state to `/api/oidc_callback` itself.

The API path works too, for example `https://nginx-ui.example.com/api/oidc_callback`, written without a trailing slash. Nginx UI then finishes the login first and sends the browser on to the login page.

## Scopes
- Type: `string`

Space-separated scopes to request. When empty, Nginx UI requests `openid profile email`.
When set, the value replaces the defaults entirely, so include `openid` yourself (and `email` or `profile` if the claim you use as Identifier needs them), for example `openid profile email`.

## Identifier
- Type: `string`

The ID token claim whose value must equal the Nginx UI username, for example `sub`, `email`, `preferred_username`, `oid`, or `upn`.
The user must already exist in Nginx UI, unless you let OIDC [create users](#creating-users-on-the-first-login).
Nginx UI usernames can be up to 255 characters, so a full email address or UPN fits.

When Identifier is set, only that claim is used. If the claim is missing, is not a string, or is empty, the login is refused and the error names the claim; there is no fallback to other claims.

When Identifier is empty, Nginx UI uses the first claim present in this order:

1. `email`, only when the provider marks it verified (see below)
2. `sub`

Display-name claims such as `name` are never used, and `preferred_username` is only used when you configure it explicitly, because many providers let end users choose or change it. Configure `preferred_username` only if your provider guarantees it is unique and controlled by the provider.

Whenever `email` is the claim that resolves the user, whether configured as Identifier or selected by default, the provider must also send `email_verified` as `true` (the string `"true"` is accepted too). Otherwise the login is refused. If `email` is present but not verified and you want to match on `sub` instead, set Identifier to `sub`.

When a login is refused or no matching user exists, the error response includes `identifier`, `resolved_by`, and `resolved_username` to help you check the mapping.

## TrustUnverifiedEmail
- Type: `bool`
- Default: `false`
- Version: `>= v2.9.5`

Accept the `email` claim as the identifier even when the provider does not send `email_verified=true`.
Some providers, such as Microsoft Entra ID, never emit `email_verified`. Prefer a stable claim like `sub`, `oid`, or `preferred_username` for those providers.
Enable this option only if you are certain the provider does not let users set an email address they do not own: anyone who can make the provider issue a token with a matching `email` value can sign in as that Nginx UI user.

## Creating users on the first login

By default an administrator adds every user before they can sign in. With the settings below, Nginx UI creates the user itself when a provider account signs in for the first time. This is available since `v3.3.0`.

```ini
[oidc]
AutoCreateUser = true
GroupsClaim    = groups
AllowedGroups  = nginx-ui-users
AdminGroups    = nginx-ui-admins
```

Members of `nginx-ui-admins` become administrators, members of `nginx-ui-users` become [read-only users](./user-roles), and everyone else is refused.

::: warning
An administrator can change the Nginx configuration and open a terminal on the host. List only groups in `AdminGroups` whose members may do that. Read-only users still see the whole configuration.
:::

### AutoCreateUser
- Type: `bool`
- Default: `false`

Create a local user when an allowed account signs in and no user matches it.
The option has no effect while both `AllowedGroups` and `AdminGroups` are empty: otherwise everyone your provider knows would get an account.

### GroupsClaim
- Type: `string`
- Default: `groups`

The ID token claim that lists the groups of the account. It must be a top-level claim that holds a string or a list of strings; the UserInfo endpoint is not read. Many providers only send it after you add a scope or a claim mapping, and then you may also have to add that scope to [Scopes](#scopes).

### AllowedGroups
- Type: `string`, comma-separated

```ini
[oidc]
AllowedGroups = nginx-ui-users, web-team
```

The groups whose members get a user. One matching group is enough. Names are compared exactly, including upper and lower case. Write a comma inside a name as `\,`, for example `cn=nginx\,ou=groups\,dc=example\,dc=com`.

### AdminGroups
- Type: `string`, comma-separated

The groups whose members are administrators, written like `AllowedGroups`. They do not have to be repeated there.

- With `AdminGroups` set, the groups decide the role of every user that was created this way, at **every login**. A role changed in Manage Users lasts until the next login.
- A role that changes at a login applies at once to all sessions of the user. Between logins Nginx UI does not ask the provider, so an account that leaves the group stays an administrator until its next login; sessions last up to 24 hours. Change the role, or [disable](./users#disable-a-user) or delete the user in Nginx UI to act immediately.
- Without `AdminGroups`, created users are read-only. An administrator can change the role in Manage Users, and it stays that way.
- The last enabled administrator keeps the role even after leaving the group, and the log says so. That does not guarantee access: if this user was created by OIDC and leaves **all** groups, or the provider stops sending the groups, its next OIDC login is refused. Unless an administrator set a password for it, nobody may be able to sign in as an administrator. The [`reset-password`](./reset-password) command recovers the instance. To avoid this, keep an administrator who signs in with a password.

### How created users behave

- **They belong to one provider account.** Nginx UI stores the issuer and the `sub` claim with the user. Another account cannot sign in to it, even if it gets the same username later. If the username changes at the provider, the account keeps its Nginx UI user and the old name.
- **The group is checked at every login.** After an account leaves all of these groups, its next login is refused. This also holds after you turn `AutoCreateUser` off, so keep the group settings while such users exist. Sessions that are already open last up to 24 hours and access tokens until they expire; [disable](./users#disable-a-user) or delete the user in Nginx UI to end both at once.
- **They have no password.** Password login is refused, and so is signing in with a passkey alone. The user cannot set a password either; an administrator can set one in Manage Users, which allows both. The `reset-password` command only affects the initial user.
- **MFA** works as for every other OIDC login: when MFA is required and [MFARequiredForSSO](./config-auth#mfarequiredforsso) is on, the first login goes straight to enrolling a second factor. Without it, the provider is responsible for MFA. Enrolling from the profile page asks for the current password, so it needs one set by an administrator.

### Users that already exist

- Users added by an administrator keep working as before: they are matched by username, and the group settings do not apply to them, not even `AdminGroups`.
- A disabled user stays disabled. The login is refused.
- A deleted user stays deleted, and no new user is created under its name. Recover it from the trash, or delete it permanently to let the account start over with a new user.
- No user is created when its name differs from an existing one only in case, when it has leading or trailing spaces or invisible characters, or when it is longer than 255 characters.
- No user is created from an unverified email address, even with `TrustUnverifiedEmail`. Use another [Identifier](#identifier) in that case.

If you move to another provider, or its issuer URL changes, the created users no longer match. Delete them permanently, so that new ones are created at the next login.

## Entra ID example

```ini
[oidc]
ClientId     = <application-id>
ClientSecret = <client-secret>
Endpoint     = https://login.microsoftonline.com/<tenant-id>/v2.0
RedirectUri  = https://nginx-ui.example.com/
Scopes       = openid profile email
Identifier   = preferred_username
```

In a single-tenant Entra ID app, `preferred_username` is usually the user principal name (for example `alice@example.com`). Microsoft documents it as mutable, so use it only if your tenant administrators control UPN changes; `oid` is the immutable alternative.
Entra ID does not emit `email_verified`, so `Identifier = email` is refused unless you also set `TrustUnverifiedEmail = true`; see [TrustUnverifiedEmail](#trustunverifiedemail) for the risk before doing so.

Register the redirect URI in the Entra ID app registration (Authentication > Redirect URI, web platform).
Note that Entra ID authorization codes are long (around 1300 characters); Nginx UI accepts codes of any length, so no truncation or "Missing code or state" errors should occur.

The same options can be set with environment variables: `NGINX_UI_OIDC_ENDPOINT`, `NGINX_UI_OIDC_CLIENT_ID`, `NGINX_UI_OIDC_CLIENT_SECRET`, `NGINX_UI_OIDC_REDIRECT_URI`, `NGINX_UI_OIDC_SCOPES`, `NGINX_UI_OIDC_IDENTIFIER`, `NGINX_UI_OIDC_TRUST_UNVERIFIED_EMAIL`, `NGINX_UI_OIDC_AUTO_CREATE_USER`, `NGINX_UI_OIDC_GROUPS_CLAIM`, `NGINX_UI_OIDC_ALLOWED_GROUPS`, `NGINX_UI_OIDC_ADMIN_GROUPS`.
