# Command Line Interface

The `nginx-ui ctl` command manages a running Nginx UI instance through its
management API. It is available since `v2.5.3`. It is intended for infrastructure-as-code, configuration-as-code,
deployment automation, and remote administration.

## Create an access token

1. Sign in to Nginx UI as an administrator. Read-only users can create tokens too, but only with read scopes.
2. Open **Preference** > **Access Tokens** and select **Create Token**.
3. Create a token with the smallest required scope and an expiration date.
4. Copy the token immediately. Nginx UI does not display it again.

The API scopes are:

| Scope | Access |
| --- | --- |
| `api:read` | `GET`, `HEAD`, and `OPTIONS` management API requests except [those that act on something](#get-requests-that-act-on-something) and plugin logs, with stored secrets hidden |
| `api:write` | Mutating management API requests and API read access, including stored secrets except plugin form values |

The other two scopes, `mcp:read` and `mcp:write`, are for [MCP clients](./mcp).

### What a read token does not see

`api:read` is a read-only role and never receives stored secrets. Use an
`api:write` token when automation needs to export keys or read the other stored
credentials.

**Redacted values.** Responses keep their shape and every non-secret field, but
secret values are replaced by `__NGINX_UI_REDACTED__`:

- notifier configuration values;
- header values and request bodies of site health checks;
- the user information and query values of monitor, probe and click URLs and of
  the request path, also where a check error, a title or a notification quotes
  such a URL;
- DNS provider credentials attached to DNS domains;
- the private key in certificate details. The certificate there holds only the
  certificates of its file, without a private key or other content kept in the
  same file. Of the challenge options of a certificate (`challenge_config`), only
  `credential_id` and boolean values are shown.

**Addresses.** A stored address that holds a password, a token, a query or a
fragment is shown only as scheme, host and port, for example
`http://proxy.example:3128`. It is shown as `__NGINX_UI_REDACTED__` when the host
cannot be told for sure, such as for an address without a scheme or a password
with an unescaped `/`, `?` or `#`. Other addresses are shown in full, unless an
`@` in the path leaves a doubt. A secret in the path itself is not recognized.

- This applies to the proxies, mirrors and endpoints in the settings, the proxy
  and CA address of an ACME account, the S3 endpoint of an automatic backup, and
  plugin catalogs, also where an error or a notification quotes one. An error
  about an address that is not a valid URL says only that.
- The same goes for an address in the status messages of plugins,
  synchronizations and checks: the last message of a blocklist source or an
  upstream discovery, the message of a certificate deployment, the last error of
  a plugin or of DDNS, the results of a synchronization with other nodes, and the
  message of an upstream check.
- A plugin catalog with a hidden part ends in a short mark, such as
  `#1f0c9ab24d7e`, that tells it apart from a similar one. Send the address back
  as you received it in the `source` parameter of the plugin marketplace. The
  mark changes when Nginx UI restarts.

**Secret files.** Reading a secret file is refused with `403` and error code
`40019`. This covers `GET /api/config`, `GET /api/sites/:name`,
`GET /api/streams/:name`, `GET /api/snippets/:file` and rendering with
`GET /api/templates/block/:name?origin=custom`. Secret files are:

- `.key` and `.htpasswd` files;
- any file containing a PEM or PGP private key block;
- any file that the Nginx configuration names in `ssl_certificate_key`,
  `ssl_password_file` or `ssl_key_log` (including the `proxy_`, `grpc_`, `uwsgi_`
  and other module variants), `ssl_session_ticket_key`, `ssl_ech_file`,
  `quic_host_key`, `auth_basic_user_file` or `auth_jwt_key_file`. The
  configuration is read the way Nginx reads it, following every `include`.

Revisions of those files in configuration history are redacted, and snippet and
template lists show such a snippet under its file name, without the details from
its header. A log below the configuration directory is refused in the same way,
and a search of the configuration list does not match its content unless a remote
node runs an older version. Certificates and other configuration files stay
readable.

**Conversations and logs.**

- Reading assistant conversations (`GET /api/llm_sessions`,
  `GET /api/llm_sessions/:session_id` and `GET /api/llm_messages`) is refused with
  `403`, because a conversation is free text that may quote configuration and
  credentials.
- Older log lines (`GET /api/nginx_log/entries`) are refused with `403` as well.

**Remote nodes** (`X-Node-ID`).

- When a node runs a version that does not confirm it applies the rule for secret
  files, reading any file, site, stream or snippet of that node, and searching its
  configuration, site or stream list, is refused with `403` and error code `40304`
  until the node is upgraded. Its snippet and template lists show every snippet
  under its file name, without the details from its header.
- The site navigation WebSocket feed of a node is refused with `403` and error
  code `40301`, because the controller does not redact this feed. Use
  `GET /api/site_navigation` instead.

### What no token sees

These rules apply to every service token, `api:write` included:

- The DNS credential, ACME account and auto-backup endpoints omit their
  credential fields, including the S3 keys and the form values of a plugin
  storage backend (`storage_config`).
- The form values of a plugin probe kind on a site health check (`probe_config`)
  are replaced by `__NGINX_UI_REDACTED__`, because the plugin defines that form
  and any of its values may be a credential. Saving a health check back with the
  `probe_config` it returned, every value still the placeholder, or without
  `probe_config`, keeps the stored values as long as the probe kind and the probe
  target URL stay the same. To change the kind, the target or any value, send
  every value; the placeholder mixed with other values is refused.
- The live log feed (`GET /api/nginx_log`) replaces the values of credential
  parameters, such as `token` or `X-Secure-Session-ID`, with `[REDACTED]`, and
  leaves out the rest of a line whose beginning it did not read. An older version
  on a remote node does not replace them for an `api:write` token.

This keeps the values out of API answers. It does not limit what else an
`api:write` token may do, such as exporting a backup. Such a backup leaves out the
credentials of the installation, see
[Backups made with a service token](./config-backup#backups-made-with-a-service-token).

### GET requests that act on something

Some endpoints act on something although they are `GET` requests, most of them
because they open a WebSocket. They need an `api:write` token and answer an
`api:read` token with `403`, also through `X-Node-ID`:

| Endpoint | What it does |
| --- | --- |
| `/api/domain/:name/cert`, `/api/nodes/:id/domain/:name/cert` | Issues a certificate, for this node or for another one |
| `/api/certs/:id/revoke` | Revokes a certificate |
| `/api/sites/:name/https` | Issues a certificate and enables HTTPS for a site |
| `/api/backup` | Creates a backup |
| `/api/llm_messages` | Opens the assistant conversation of a file and creates it when there is none |
| `/api/geolite/download` | Replaces the GeoLite database |
| `/api/system/restart`, `/api/upgrade/perform` | Restarts or upgrades Nginx UI |

Plugin logs (`GET /api/plugins/:id/logs`) change nothing, but need
administrator access or an `api:write` token too, because a plugin may write
passwords or tokens to its log. Versions up to `v3.6.1` accepted an `api:read`
token. Switch automation that reads plugin logs with one to an `api:write`
token. In a cluster, upgrade the node that receives the requests: an upgraded
node cannot tell who asked an older one.

The log of Nginx UI itself repeats what plugins write. The live log view
refuses its log files (`info.log`, `error.log` and their backups), and a file
its output is redirected to, to an `api:read` token. It does not recognize
copies, such as the system log, or a log it reads over SFTP. Keep those out of
every directory logs can be read from: the directories of the default logs, the
Nginx prefix and [LogDirWhiteList](./config-nginx#logdirwhitelist).

An `api:read` request to a remote node (`X-Node-ID`) is refused with `400` and
error code `40003` when a server on the way could read its path as another
endpoint, by decoding it again, cutting it at a `?` or `#` in a name, or taking
a backslash for a slash. Examples are `/api/sites/a%252fhttps` and
`/api/sites/a%3Fb/logs`. Names with control characters and paths over 8 KB with
escaped characters are refused too. Other names are relayed.

### Other limits

MCP scopes are independent of API scopes. Granting `mcp:write` does not grant
management API access, and granting `api:write` does not grant MCP access.

A WebSocket opened with a service token is closed when the token is revoked,
rotated or expires, and when its creator is disabled, deleted or gets another
role.

Service tokens cannot access interactive account security operations, create or
modify interactive users, reveal protected settings, manage other service
tokens, or open the web terminal. The `api:read` scope may list and inspect
users, but user creation, modification, deletion, and recovery require an
authenticated interactive administrator session.

Service tokens can never take the two-factor step-up, so an `api:write` token
manages plugins only within what an administrator already trusts. A token may
install, update and enable plugins whose package is signed with an `official` or
`verified` key, and disable or uninstall any plugin. It cannot install or enable
a `community` or `unsigned` package (marketplace community plugins and packages
signed by a trusted publisher included), name a signing key in
`author_public_key`, approve the permissions a plugin asks for (a plugin whose
permissions are not approved yet stays disabled until an administrator approves
them), push a `community` plugin to cluster nodes or make it sync automatically,
change the marketplace sources, answer the
[marketplace requests](./config-plugin#marketplace-requests) question or
dismiss its notice, or change the settings that decide what can be
installed: `developer_mode`, `allow_community_plugins`,
`allow_insecure_download_url`, `allow_uploads`, `trusted_public_keys`,
`marketplace_enabled`, `marketplace_sources` and `default_sync_policy` in the
plugin section, and `github_proxy` in the http section, which serves the
catalogs and packages hosted on GitHub. Through `X-Node-ID`, a token cannot
install, update, enable or sync plugins on a remote node, change its marketplace
sources, answer its marketplace requests question or dismiss its notice, or save
its plugin settings or GitHub proxy; disabling, uninstalling
and the other plugin management routes are still relayed.

Requests to the [HTTP endpoints of a plugin](/plugin/http)
(`/api/plugins/<plugin id>/http/`) are not relayed for a service token. With
`X-Node-ID` or `--node-id`, a request the scope of the token allows is refused
with `403` and error code `40306`. Call that node directly instead, with a
service token created on it.

## Configure the client

Set the endpoint and keep the token in a file readable only by the account that
runs the automation:

```bash
export NGINX_UI_CTL_ENDPOINT=https://nginx-ui.example.com
nginx-ui ctl --token-file /run/secrets/nginx-ui-token users list
```

The endpoint can also be supplied with `--endpoint` or
`NGINX_UI_CTL_ENDPOINT`. The token can be supplied through
`NGINX_UI_CTL_TOKEN`, `--token-file`, or `--token-stdin`. Prefer a secret file
or standard input so the token does not appear in command history or process
arguments.

For a private certificate authority, pass its PEM bundle with `--ca-file`.
Use `--node-id` to route a supported request to a specific cluster node.
A request times out after 30 seconds; change this with `--timeout`, for example
`--timeout 2m`.

### Interactive administrator token

Some commands below refuse a service token and need the session token of a
signed-in administrator instead. The web interface sends it in the
`Authorization` request header of its API requests, where you can copy it with
the developer tools of your browser. It is valid for up to 24 hours and ends
when you sign out or change your password.

`ctl` cannot complete a two-factor verification. If the account has a second
factor, commands that change users or tokens are refused with `401`; use the web
interface for them.

## Common operations

List users with an `api:read` service token:

```bash
nginx-ui ctl --token-file /run/secrets/nginx-ui-token users list
```

Create a user with an [interactive administrator token](#interactive-administrator-token):

```bash
nginx-ui ctl --token-file /run/secrets/admin-session-token users create \
  --name deploy-user --password-file /run/secrets/deploy-user-password
```

::: warning
`users create` creates an administrator. To create a read-only user, send the
role through the generic command:

```bash
nginx-ui ctl --token-file /run/secrets/admin-session-token api \
  --method POST --data-file user.json users
```

with `user.json` containing
`{"name": "viewer", "password": "<password>", "role": "read_only", "status": true}`.
:::

`users create` accepts passwords of up to 20 characters. The web interface and
the API accept up to 72.

The predefined-user environment variables remain useful for the initial user
in skip-installation deployments. After installation, use the web interface or
`ctl users create` with an interactive administrator token. Administrators who
have two-factor authentication enabled should use the web interface so the
secure-session verification can be completed.

List certificates and register certificate files that already exist on the
Nginx UI server:

```bash
nginx-ui ctl --token-file /run/secrets/nginx-ui-token certificates list
nginx-ui ctl --token-file /run/secrets/nginx-ui-token certificates import \
  --name example.com \
  --cert /etc/nginx/ssl/example.com/fullchain.pem \
  --key /etc/nginx/ssl/example.com/privkey.pem
```

The dedicated certificate commands omit certificate and private-key PEM data
from their output so CI logs do not capture key material.

Check certificates for [advisories](./cert-migration), such as settings a
certificate authority no longer issues, and ignore or fix them:

```bash
nginx-ui ctl --token-file /run/secrets/nginx-ui-token certificates audit --include-ignored
nginx-ui ctl --token-file /run/secrets/nginx-ui-token certificates ignore \
  --cert 7 --rule ca_discontinued --reason "moving to another CA"
nginx-ui ctl --token-file /run/secrets/nginx-ui-token certificates unignore --id 3
nginx-ui ctl --token-file /run/secrets/nginx-ui-token certificates fix \
  --cert 7 --rule must_staple_unsupported
```

`certificates audit` exits with status `3` when at least one advisory needs
action, so it can gate a pipeline. `--cert` takes a certificate ID, and
`--all-certs` ignores a rule for every certificate. On the node itself,
`nginx-ui cert audit`, `cert ignore`, `cert unignore` and `cert fix` do the same
without a running server or a token; see
[Command Line](./cert-migration#command-line) in the migration guide.

Inspect and control Nginx:

```bash
nginx-ui ctl --token-file /run/secrets/nginx-ui-token nginx status
nginx-ui ctl --token-file /run/secrets/nginx-ui-token nginx test
nginx-ui ctl --token-file /run/secrets/nginx-ui-token nginx reload
nginx-ui ctl --token-file /run/secrets/nginx-ui-token nginx restart
```

## Call any management API

The generic `api` command provides coverage for management operations that do
not have a dedicated command:

```bash
nginx-ui ctl --token-file /run/secrets/nginx-ui-token api 'sites?page=1'
nginx-ui ctl --token-file /run/secrets/nginx-ui-token api \
  --method POST --data-file site.json sites
```

Paths are resolved below `/api`. Query strings are preserved, but absolute URLs
are rejected so credentials cannot be redirected to another host. Request and
response bodies are limited to 16 MiB.

## Errors

When the API refuses a request, `ctl` writes the HTTP status and the message of
the error to standard error and exits with status `1`. An error with a code
ends with its scope and code:

```text
Nginx UI API returned HTTP 403: service tokens are not accepted for the HTTP endpoints of a plugin on a remote node. Call that node directly with one of its own service tokens (middleware error 40306)
```

The line starts with the date and time. When the response holds more than a
message, such as the fields that failed validation, or is not JSON, `ctl`
prints it unchanged. Scripts should look for the scope and code rather than the
wording of the message.

## Token lifecycle

Listing, creating, rotating, and revoking service tokens requires an
[interactive administrator token](#interactive-administrator-token). For an
account with a second factor, only `tokens list` works; manage the tokens under
**Preference** > **Access Tokens** instead:

```bash
nginx-ui ctl --token-file /run/secrets/admin-session-token tokens list
nginx-ui ctl --token-file /run/secrets/admin-session-token tokens create \
  --name ci --scope api:write --expires-at 2027-01-01T00:00:00Z
nginx-ui ctl --token-file /run/secrets/admin-session-token tokens rotate TOKEN_ID
nginx-ui ctl --token-file /run/secrets/admin-session-token tokens revoke TOKEN_ID
```

Rotation invalidates the previous token immediately. Revocation is permanent.

## Related

- [Users and sign-in](./users)
- [User roles](./user-roles)
- [MCP](./mcp)
- [Certificate migration guide](./cert-migration)
