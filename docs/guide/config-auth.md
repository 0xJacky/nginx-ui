# Auth
From v2.0.0-beta.26, you can configure sign-in protection in the `auth` section of the configuration file.

`IPWhiteList` and `TrustedProxies` can only be set in `app.ini` or with [environment variables](./env#auth). Administrators can also change `BanThresholdMinutes`, `MaxAttempts`, `MFARequired` and `MFARequiredForSSO` under **Preference** > **Auth**.

## IPWhiteList
- Type: `string`
- Example: `10.0.0.1` or `192.168.1.0/24`

```ini
[auth]
IPWhiteList = 10.0.0.1
IPWhiteList = 192.168.1.0/24
IPWhiteList = 2001:db8:1234::/48
```

By default, if you do not set the `IPWhiteList`, all IP addresses are allowed to access the Nginx UI.

Once you set the `IPWhiteList`, only the users from IP addresses in the list, `127.0.0.1` and `::1` can access the Nginx UI,
others will receive a `403 Forbidden` error.

Each entry is an IPv4 or IPv6 address or a CIDR network. To limit who can reach
the sign in page at all, see
[Restrict access to Nginx UI](./nginx-proxy-example#restrict-access-to-nginx-ui).

## TrustedProxies
- Type: `string`
- Version: `>= v2.6.0`
- Example: `127.0.0.1`

```ini
[auth]
TrustedProxies = 127.0.0.1
TrustedProxies = ::1
TrustedProxies = 10.0.0.0/8
```

`TrustedProxies` controls which direct proxy IP addresses or CIDRs may supply
`X-Forwarded-For` and `X-Real-IP`. Leave it empty when Nginx UI is not behind a
reverse proxy. The official Docker image automatically trusts only its bundled
loopback Nginx proxy. Custom reverse proxies must be listed explicitly, and the
application must be restarted after changing this setting. Never use
`0.0.0.0/0` or `::/0`. Entries under `TrustedProxies` in the `[server]` section
count as well.

## BanThresholdMinutes
- Type: `int`
- Default: `10`

The length, in minutes, of the window in which failed sign-ins from one IP address are counted. The window starts with
the first failure. When the address reaches `MaxAttempts`, it is blocked from signing in until the window ends. With the
defaults, that is 10 minutes after the first failure. A successful sign-in resets the count.

## MaxAttempts
- Type: `int`
- Default: `10`

The number of failed sign-ins from one IP address within `BanThresholdMinutes` that blocks the address. The limit belongs
to the address, not to the user name. To lift a block early, see [Unblock an address](./users#unblock-an-address).

Both settings also limit how often a signed-in account can enter a wrong TOTP or recovery code when it confirms a
protected operation. That limit counts per account.

## SecureSessionTimeoutMinutes
- Type: `int`
- Default: `10`
- Version: `>= v2.6.0`

Controls how many minutes a successful TOTP or passkey verification authorizes
protected operations. The setting does not change the normal login session
lifetime. Values must be positive; missing, zero, and negative values use the
10-minute default.

## MFARequired
- Type: `bool`
- Default: `false`, but new installations save `true`
- Version: `>= v2.9.0`
- Environment variable: `NGINX_UI_AUTH_MFA_REQUIRED`

Requires TOTP or a usable passkey for every account at its next sign-in.
Existing sessions remain active. Individual account requirements remain in
effect when this global setting is disabled.

The install wizard, and a skip installation deployment that creates its
[predefined user](./env#predefined-user) in an unused database, turn this on
unless `NGINX_UI_AUTH_MFA_REQUIRED=false` is set or the wizard switch is turned
off. Writing `MFARequired = false` into a pre-seeded `app.ini` does not opt out,
because Nginx UI saves every key on its first start; use the environment
variable. Existing installations keep their value when they upgrade. See
[MFA policy and recovery](./mfa#new-installations).

## MFARequiredForSSO
- Type: `bool`
- Default: `false`
- Version: `>= v2.9.0`
- Environment variable: `NGINX_UI_AUTH_MFA_REQUIRED_FOR_SSO`

When enabled, OIDC and Casdoor sign-ins also require local MFA verification
for enrolled accounts and enrollment for accounts with an effective MFA
requirement. See [MFA policy and recovery](./mfa).
