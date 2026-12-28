---
outline: [2, 3]
---

# Permissions and Security

## What a Plugin Can Do

::: danger
A plugin's server process runs as the same operating system user as Nginx UI.
Nothing sandboxes it: it can read the files that user can read and open
network connections like any other program. Installing a plugin therefore
means trusting whoever published it, which is what
[signatures and trust levels](./signing.md) help people decide.
:::

Permissions are a different thing. They decide which **Nginx UI features** a
plugin may use (its key-value store, stored credentials, notifications, the
REST API of Nginx UI) and which data Nginx UI hands to it (certificates,
access logs). They also tell the person installing the plugin what it is
going to do.

Each plugin gets a data directory of its own, which it alone may write to.
Resource limits, where Nginx UI applies them, bound what a process consumes,
not what it may access.

## Permissions

A plugin lists the permissions it needs in the `permissions` array of its
manifest:

| Permission | What it allows |
| --- | --- |
| `kv` | The key-value store: `host.kv.get`, `set`, `delete` and `list`. |
| `network` | Nothing Nginx UI enforces. It declares that the plugin itself makes outbound network connections, and should be requested by every plugin that talks to a vendor. Required by `security.blocklist` and `upstream.discovery`. |
| `cron` | Registering scheduled calls at runtime with `host.cron.register` and `unregister`. |
| `notify` | Raising notifications in Nginx UI with `host.notify`. |
| `metrics.read` | Reading Nginx UI's metrics with `host.metrics.snapshot`. |
| `core_api` | Calling the Nginx UI REST API from the browser bundle through `registry.coreHttp`. See [Permissions in the Browser](#permissions-in-the-browser). |
| `mcp` | Publishing the plugin's tools to MCP clients. Required by `mcp`. |
| `cert.deploy` | Receiving certificates and their private keys in `deploy.push`. Required by `cert.deploy`. |
| `log.read` | Receiving every nginx access log line in `log.push`. Required by `log.sink`. |
| `log.files` | Listing the nginx log files with `host.logs.list`, receiving the `log.paths_changed` event, and reading those files and their rotated copies. |
| `nginx.snippet` | Keeping nginx configuration snippets with `host.nginx.snippet.*`. Nginx UI tests the configuration and reloads nginx for every change. |
| `nginx.config.read` | Reading the nginx configuration files with `host.nginx.config.list` and `get`. |
| `sites.read` | Listing the sites and their server names with `host.sites.list`. |
| `certs.read` | Listing the certificates, without their private keys, with `host.certs.list`. |
| `credentials.read:<kind>` | Reading stored credentials of one kind with `host.credentials.get`, for example `credentials.read:dns`. |

`host.log`, `host.settings.get`, `host.i18n.locale` and `host.activity.set`
need no permission.

Request only what the plugin uses. The linter warns about a permission that
no capability needs, and about a vendor facing capability without `network`.

### Granted and Requested Permissions

The manifest lists what the plugin asks for. The person installing the
plugin approves that list, and only approved permissions count: a call that
needs a permission the plugin does not hold fails with the
[permission denied error](./protocol.md#error-codes) and does nothing.

When an update asks for a permission the person has not approved, Nginx UI
does not grant it silently. The updated plugin stays stopped, and its
capabilities stay unavailable, until someone approves the new list. An update
that only drops permissions needs no approval, and a dropped permission needs
a new approval if a later version asks for it again. A running plugin therefore
always holds every permission its manifest asks for. The handshake tells the
process which permissions it holds, see [Lifecycle](./lifecycle.md#handshake).

### Permissions in the Browser

Nginx UI enforces permissions on the plugin process, where every host call is
checked. A browser bundle is different: it runs in the Nginx UI page, with the
same origin and the same signed in session as the rest of the interface.
Nothing in the browser can stop a bundle from sending its own requests to the
REST API.

The `core_api` permission therefore keeps honest bundles to what they
declared, and tells the person installing the plugin that its bundle talks to
the REST API; it is not a security boundary. A bundle that calls the REST API
declares `core_api` and goes through `registry.coreHttp`, never around it.
Judge a plugin with a browser bundle by who publishes it, as you would its
process.

::: danger Breaking change: `core_api` is enforced
Before the first release that enforces this, a bundle without `core_api`
still received a working `registry.coreHttp` (its first call only logged a
deprecation warning), and `window.NginxUI.shared.http` exposed the same client
without any check. Now every `registry.coreHttp` call of a plugin whose
approved permissions lack `core_api` rejects, and
`window.NginxUI.shared.http` is undefined. A bundle that still uses either
fails at runtime, and the host cannot migrate it.

To migrate a browser bundle:

- add `core_api` to `permissions` in `plugin.json`;
- replace every `window.NginxUI.shared.http` call with `registry.coreHttp`;
- keep `registry.http` for the plugin's own endpoints;
- use [the page bridge](./pages.md#calling-the-plugin) from a static page,
  which cannot call the REST API at all;
- raise the plugin's major version and set `min_nginx_ui_version` to the first
  release that enforces this change; fill the number in when that release is
  known rather than guessing one.

Adding `core_api` to an update asks the operator for a new approval. Until the
operator approves it, the updated plugin stays stopped and its capabilities
stay unavailable; this is the same rule as any new permission, see
[Granted and Requested Permissions](#granted-and-requested-permissions).

The only compatibility exception is `GET /dns_credentials`: a plugin without
`core_api` still gets that list from `listDnsCredentials`, without secrets and
without pagination, so a DNS-01 release from before that helper keeps its
credential picker. Every other path and method rejects.

The check keeps honest bundles to what they declared; it is not a security
boundary, because a bundle runs in the page and can send its own requests.
Static pages are different: they run in a sandboxed frame with an opaque
origin, cannot call the REST API, and reach their plugin through
[the page bridge](./pages.md#calling-the-plugin).
:::

### Sensitive Permissions

Some permissions hand data to the plugin that needs particular care, and
Nginx UI says so when it asks for approval:

- **`mcp`** lets every MCP client Nginx UI authorizes run the plugin's tools.
  Treat tool arguments as untrusted input.
- **`cert.deploy`** gives the plugin the private key of every certificate a
  person binds to one of its targets. Treat the key as a credential and never
  keep it after the call.
- **`log.read`** and **`log.files`** give the plugin nginx logs: client
  addresses, every requested URL with its query string, referers and user
  agents. In many jurisdictions these are personal data. Treat every field as
  untrusted input and never write it to your own logs.
- **`nginx.snippet`** lets a plugin change what nginx serves wherever a
  person includes one of its snippets. Nginx UI applies a snippet only while
  the whole configuration stays valid, but the person including it trusts
  the plugin with that part of the configuration. Tell them what a snippet
  does before asking them to include it.
- **`security.blocklist`** and **`upstream.discovery`** let a plugin decide
  what nginx serves. Nginx UI parses every address and port a plugin returns
  and never copies other text into the nginx configuration, but the person
  relying on a blocklist still trusts its plugin not to deny them.

## Declaring Network Hosts

`network_hosts` lists the hosts a plugin intends to contact:

```json [plugin.json]
"network_hosts": ["api.mydns.example"]
```

Nginx UI shows the list to the person installing the plugin. It is
informational: nothing blocks other hosts.

## Explaining Permissions

`permission_reasons` says why the plugin needs a permission, in a sentence a
person can check against what the plugin does:

```json [plugin.json]
"permissions": ["log.files", "network"],
"permission_reasons": {
  "log.files": "To index the access and error logs of your sites for search and the dashboard.",
  "network": "To download the IP location database when you choose to."
},
"i18n": {
  "zh_CN": {
    "permission_reasons": { "network": "在你选择下载时获取 IP 归属地数据库。" }
  }
}
```

Nginx UI shows the reason under the permission as a note from the author,
wherever it asks the person to grant the permission: the marketplace, the
install dialog and the approval of new permissions. A permission without a
reason, or with an empty one, shows only the description of Nginx UI. An
empty translation shows the English reason.

Each key must be one of `permissions`, and a reason is at most 300
characters. [`nginx-ui plugin lint`](./rules.md#manifest-permission-reasons)
reports a key that is not and a reason that is too long, and Nginx UI
refuses to install such a manifest. Explain the use, not the
permission: Nginx UI already describes what each permission allows.

## Handling Credentials

::: danger
A credential is any value a person enters as a secret (a credential field of
a DNS provider, a `secret` setting, a `secret` configuration field of a
channel, target or backend), anything `host.credentials.get` returns, and the
private key `deploy.push` carries. A credential must never appear in:

- an error message returned to Nginx UI. Name the field instead, with the
  invalid config error and its `field` detail;
- a `host.log` call;
- the plugin's standard error.
:::

Where it helps debugging, log that a value arrived in a masked form, such as
its length or its last four characters, rather than logging nothing. The Go
SDK's `sdk.Redact` and the Rust SDK's `redact` do this.

::: warning
Treat every value of a capability's `config` as secret, not only the fields
marked `secret`: a webhook URL often embeds a token.
:::

A plugin that passes credentials to a library through environment variables
(many DNS libraries read them from the environment) must restore the
previous values right after the call, so two calls with different credentials
never see each other's values, and must never write them anywhere
persistent.

Nginx UI keeps its side of this: it stores secrets encrypted, never sends a
stored secret back to the browser, and never writes secret values to its
logs.

### Using a Stored Secret

A person saves a secret for one destination: the address stored next to it.
An endpoint of the plugin that uses a stored secret, such as one of its
[HTTP endpoints](./http.md) or an MCP tool, must never send that secret to a
destination its caller supplies. The caller could name a server of their own
and read the secret from the request that arrives there, although Nginx UI
never shows it to them. Nginx UI forwards a request to a plugin's HTTP
endpoints for every administrator and for service tokens that call the node
directly, and asks for no second factor there.

The usual case is a "Test connection" button in a
[settings panel](./webapp.md#settings-panel). It sends the form to the plugin
before anything is saved, with the placeholder `__NGINX_UI_REDACTED__` in
place of the stored secret. Handle such a request like this:

- Use the stored secret only when the destination in the request is the saved
  one: the same scheme, host, port and path once both are normalized, and the
  same TLS options, such as a switch that skips certificate verification.
- For any other destination, require the secret in the request itself and
  refuse the request without it.
- Refuse redirects, or at least never follow one with the secret: a redirect
  moves the request to a destination nobody saved.

```go
const placeholder = "__NGINX_UI_REDACTED__"

type target struct {
	URL           string `json:"url"`
	Token         string `json:"token"`
	SkipTLSVerify bool   `json:"skip_tls_verify"`
}

// destination reduces a URL to what decides where a request goes.
func destination(raw string) (string, error) {
	defaults := map[string]string{"http": "80", "https": "443"}
	u, err := url.Parse(raw)
	if err != nil || u.Hostname() == "" || defaults[u.Scheme] == "" {
		return "", errors.New("url: not an http or https address")
	}
	port := u.Port()
	if port == "" {
		port = defaults[u.Scheme]
	}
	host := net.JoinHostPort(strings.ToLower(u.Hostname()), port)
	return u.Scheme + "://" + host + path.Clean("/"+u.Path), nil
}

// tokenFor returns the token a connection test may send to req.URL.
func tokenFor(req, saved target) (string, error) {
	if req.Token != placeholder {
		return req.Token, nil // entered for this test, possibly empty
	}
	got, err := destination(req.URL)
	if err != nil {
		return "", err
	}
	want, _ := destination(saved.URL)
	same := got == want && req.SkipTLSVerify == saved.SkipTLSVerify
	if !same || saved.Token == "" {
		return "", errors.New("token: enter the token to test this address")
	}
	return saved.Token, nil
}

// testClient answers a redirect instead of following it with the token.
var testClient = &http.Client{
	Timeout: 10 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}
```

The same rule holds for a destination that is not a URL, such as a mail
server or a database: compare the host, the port and the TLS mode.

A [settings test](./lifecycle.md#testing-settings) applies this rule for you,
so a "Test connection" button needs no endpoint of your own. Declare
`bound_to` on the secret as well: a save that changes the destination while
keeping the stored secret is then refused too, see
[Which Secrets a Save Keeps](./lifecycle.md#which-secrets-a-save-keeps).
