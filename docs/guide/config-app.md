# App

## PageSize

- Type: `int`
- Default: `20`
- Version: `>= v2.0.0-beta.37`

This option sets the number of entries on a page of a list. A larger page needs fewer clicks but takes longer to load.

The `app.ini` written by the installation script and the Homebrew and OpenWrt packages sets this option to `10`.

## MaxPageSize

- Type: `int`
- Default: `0`
- Version: `>= v3.3.0`

This option limits the number of entries an API client can request on one page. `0` uses the built-in limit of 1000
entries. A negative value removes the limit. A `PageSize` above the limit stays usable.

## JwtSecret

- Type: `string`
- Version: `>= v2.0.0-beta.37`

This option is the key Nginx UI signs session tokens (JWT) with. Keep it secret: whoever knows it can create valid
session tokens.

The install wizard generates a random value. With [skip installation](./config-node#skipinstallation) enabled, Nginx UI
generates it on the first start. An empty value means that Nginx UI is not installed yet, and it shows the install wizard.
