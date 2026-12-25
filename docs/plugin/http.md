---
outline: [2, 3]
---

# HTTP Endpoints

A plugin with the `http` capability serves an HTTP API, pages or WebSockets
behind Nginx UI. Nginx UI authenticates the person, then forwards requests
under `/api/plugins/<plugin id>/http/` to the plugin. The browser bundle of the
plugin reaches them through `registry.http` and `registry.wsUrl`, see
[Browser Bundle](./webapp.md#registry).

An endpoint may redirect only within its own HTTP prefix,
`/api/plugins/<plugin id>/http/`. Nginx UI checks every `Location` value of a
3xx response, including repeated values and values under differently cased
header names. If any value leaves that prefix, is absolute or is
protocol-relative, the whole response is refused: the browser follows a
redirect with the host's headers and could reach the REST API or another
plugin. Such a response becomes a 503 error without the upstream body. Each
`Location` is evaluated as the browser receives it: CR and LF become spaces
and leading and trailing spaces and tabs are trimmed first, matching what
net/http writes. A raw path, before any query or fragment, that contains
`%2f`, `%5c` or `%2e` in any letter case is refused even if decoding would
keep it inside the prefix: nginx and browsers decode escapes and resolve dot
segments before routing, while Go resolves the still-escaped path, so an
encoded dot such as `%2e/../` can leave the prefix for them even though it
cancels out here. Escapes in a query or fragment are not checked.

The bridge also removes `X-Accel-Redirect` from plugin responses on both
transports, whatever its casing, while keeping `X-Accel-Buffering`: nginx
would follow an internal redirect past these checks without changing the
browser URL, and buffering only tunes streaming.

A plugin may set cookies of its own, but not those of Nginx UI. The bridge
removes a `Set-Cookie` value that has no valid name or one of these names:
`_nginx_ui_secure_session`, `_nginx_ui_secure_session_http`, `oidc_state`,
`casdoor_state` and `secure_session_id`. It also removes `Clear-Site-Data`,
which would delete the cookies and storage of Nginx UI. Requests reach the
plugin without cookies, see [Who Is Calling](#who-is-calling), and when the
plugin runs on another node of the cluster, none of its cookies reach the
browser. Keep state on the plugin's side or in the browser bundle instead.

```json [plugin.json]
"capabilities": ["http"],
"http": { "listen": "unix" }
```

`listen` chooses how requests reach the plugin:

| Value | How it works | Use it for |
| --- | --- | --- |
| `unix` | The plugin runs an HTTP server of its own, and Nginx UI proxies to it. WebSockets and streamed responses pass through. | Almost everything. |
| `rpc` | Nginx UI sends every request as one `http.handle` call over the plugin protocol. No streaming. | Small APIs in plugins that cannot run a server. |

## With an SDK

Both SDKs serve `unix` and do the rest of this page for you: they open the
listener, check the secret, read the user headers and shut down cleanly. Give
the Go SDK any `http.Handler`, and the Rust SDK any
`async fn(Request<Incoming>) -> Response<HttpBody>`:

::: code-group

```go [Go]
func main() {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /hello", func(w http.ResponseWriter, r *http.Request) {
		user := sdk.UserFromRequest(r)
		fmt.Fprintf(w, "hello %s", user.Name)
	})

	sdk.Serve(sdk.Plugin{HTTP: mux})
}
```

```rust [Rust]
use nginxui_plugin_sdk::http::{
    text_response, user_from_request, HttpBody, Incoming, Request, Response, StatusCode,
};
use nginxui_plugin_sdk::Plugin;

async fn hello(req: Request<Incoming>) -> Response<HttpBody> {
    let user = user_from_request(&req);
    text_response(StatusCode::OK, format!("hello {}", user.name))
}

fn main() {
    nginxui_plugin_sdk::serve_blocking(Plugin::new().http(hello));
}
```

:::

In Rust, a router such as axum serves a request with
`router.oneshot(req.map(Body::new))` inside such a function. The rest of this
page is for plugins written without an SDK.

## Serving with `unix`

### Where to Listen

- **Unix socket.** On Linux and macOS the plugin listens on
  `<NGINX_UI_PLUGIN_DATA_DIR>/http.sock`, exactly that path. Remove a stale
  socket file before listening, create the socket with mode `0600` and remove
  it on exit. When the data directory path is too long for a socket path (104
  bytes on macOS, 108 on Linux), the plugin cannot serve and should fail the
  handshake with an internal error that says why.
- **Named pipe.** On Windows the plugin creates a named pipe under a random
  name, such as `\\.\pipe\nginx-ui-plugin-<random>`, and reports it as
  `http_pipe` in its [handshake](./lifecycle.md#handshake) answer. Create the
  first instance so that it fails when the name exists, allow only the user
  the plugin runs as and refuse remote clients. A plugin that cannot open a
  named pipe listens on `127.0.0.1` with a free port and reports `http_port`
  instead.

The listener must accept connections before the plugin answers the handshake.
Nginx UI accepts only a pipe on the local machine whose name starts with a
letter or digit and uses letters, digits, dots, dashes and underscores; any
other name fails the handshake.

### Checking the Secret

Other local processes may reach the listener, so Nginx UI proves itself on
every request:

- At each start Nginx UI generates a random secret and passes it in the
  environment variable `NGINX_UI_PLUGIN_HTTP_SECRET`.
- It sends the secret in the `Nginx-UI-Plugin-Secret` header of every
  request it forwards, WebSocket upgrades included.
- The plugin answers `401` to every request that does not carry exactly one
  such header with the right value. Compare in constant time, never log the
  secret and do not pass the header to your handlers.

Read the variable once at start and remove it from the environment, so child
processes do not inherit it. When the variable is missing, do not open the
listener; fail the handshake with an internal error that names the variable.

### Who Is Calling

Nginx UI removes every credential meant for itself, such as `Authorization`,
`Cookie` and the headers another node of a cluster signs in with, and every
`Nginx-UI-*` header the client sent. It then sets:

| Header | Value |
| --- | --- |
| `Nginx-UI-User-ID` | Id of the signed in person. |
| `Nginx-UI-User` | Name of the signed in person. |

After checking the secret, a plugin can trust these headers. It still decides
itself what each person may do.

Both headers are empty when the request was made with a service token. Nginx
UI checks the scope of the token before it forwards the request: `api:read`
allows `GET`, `HEAD` and `OPTIONS`, every other method needs `api:write`. A
WebSocket upgrade needs `api:write` as well, since messages travel both ways.
The plugin is not told the scope, so a `GET` endpoint must not change
anything.

In a cluster, a person can select another node, and Nginx UI relays the request
to the plugin on that node. Accounts are separate on each node, so the headers
then name the initial user of the node the plugin runs on, whichever
administrator made the request. Do not rely on them there to tell people apart,
for example for permissions of a single person or in a log. Service tokens are
not relayed to plugin endpoints: Nginx UI answers `403` with error code `40306`,
and the client has to call that node directly with one of its own service
tokens. Both headers are then empty, as described above.

Nginx UI checks the `Origin` of a WebSocket before it forwards the upgrade. On
a relayed upgrade, `Origin` is the address at which the browser opened Nginx UI
on the other node, and `Host` names the node the plugin runs on. A WebSocket
library that compares the two by default refuses such a connection, so turn its
origin check off and rely on the secret.

### Shutting Down

On `plugin.shutdown` stop accepting connections, let running requests finish
within the shutdown time and close the rest. Long lived connections such as
WebSockets need closing explicitly.

## Serving with `rpc`

Each request arrives as an `http.handle` call:

```json
{
  "jsonrpc": "2.0", "id": 9, "method": "http.handle",
  "params": {
    "method": "GET",
    "path": "/status",
    "query": "verbose=1",
    "headers": { "Accept": ["application/json"] },
    "body_base64": "",
    "user": { "id": "1", "name": "admin" }
  }
}
```

| Field | Meaning |
| --- | --- |
| `method` | HTTP method. |
| `path` | Path below `/api/plugins/<plugin id>/http`. |
| `query` | Query string without the `?`. |
| `headers` | Request headers, each an array of strings. |
| `body_base64` | Request body, base64. |
| `user` | The signed in person: `id` and `name`, with the values described in [Who Is Calling](#who-is-calling). |

The answer carries `status`, `headers` (arrays of strings) and `body_base64`:

```json
{ "jsonrpc": "2.0", "id": 9, "result": { "status": 200, "headers": { "Content-Type": ["application/json"] }, "body_base64": "eyJvayI6dHJ1ZX0=" } }
```

The whole request and answer travel in one message, so keep them small (a
message is limited to 4 MiB).
