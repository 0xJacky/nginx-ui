# Http

## GithubProxy

- Type: `string`
- Version: `>= v2.0.0-beta.37`
- Default: empty, which uses `https://cloud.nginxui.com/`

This option sets the address that Nginx UI puts in front of GitHub URLs when it downloads releases of Nginx UI and
packages of plugins. Set it if you run a GitHub mirror of your own.

## HTTPProxy

- Type: `string`
- Version: `>= v2.6.0`
- Default: empty
- Example: `http://proxy.example.com:8080`

This option sets the HTTP proxy for outgoing requests of Nginx UI: the search for new versions, the download of the
GeoLite2 database, OIDC sign-in, Microsoft Teams notifications and plugins. The assistant has its own setting,
[Proxy](./config-openai#proxy).

You can set `GithubProxy` and `HTTPProxy` in **Preference** > **HTTP**.

## InsecureSkipVerify

- Version: `>= v2.0.0-beta.37`
- Type: `bool`
- Default: `false`

This option turns off the verification of TLS certificates when Nginx UI sends requests to other servers, such as nodes
and monitored sites.

::: warning
Without verification, somebody on the network path can read and change these requests. Install the CA certificate of your
servers on the host instead where possible.
:::

## WebSocketTrustedOrigins

- Type: `[]string`
- Version: `>= v2.3.4`
- Default: empty
- Example: `http://localhost:5173,https://admin.example.com`

This option lists additional browser origins that may open WebSocket connections.

Nginx UI accepts a WebSocket connection when the `Origin` header of the browser equals the address of the request, taken
from the `Host`, `X-Forwarded-Host` and `X-Forwarded-Proto` headers. A reverse proxy that forwards these headers, as in the
[Nginx proxy example](./nginx-proxy-example), needs no entry here.

Add an origin when the proxy cannot forward the public address, or when the frontend and the backend run on different
ports during development. An entry consists of the scheme, the host and the port, if it is not the default one. Keep the
list as small as possible.

The origin check is one of two protections. Every connection also needs a short-lived token that only works together with
the cookie of the browser it was issued to.
