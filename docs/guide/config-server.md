# Server

The `[server]` section of `app.ini` sets the address, the protocol and the limits of the Nginx UI server.

**Preference** > **Server** shows these settings. You can change HTTPS, HTTP/2, HTTP/3 and the certificate there. Set the
other options in `app.ini` or with an [environment variable](./env#server), then restart Nginx UI.

## Host
- Type: `string`
- Version: `>= v2.0.0-beta.37`
- Default: empty, which listens on all interfaces
- Example: `127.0.0.1`

The address on which Nginx UI listens. Set it to `127.0.0.1` when only a reverse proxy on the same machine should reach
Nginx UI.

## Port
- Type: `uint`
- Version: `>= v2.0.0-beta.37`
- Default: `9000`

The port on which Nginx UI listens. Change it if another service uses the port.

## Unix domain socket

To listen only on a Unix domain socket instead of TCP, set the `UnixSocket` key in the **`[listener]` section**. It is
available since v2.7.0.

```ini
[listener]
UnixSocket = /run/nginx-ui/nginx-ui.sock
```

The equivalent environment variable is `NGINX_UI_LISTENER_UNIX_SOCKET`.

- An empty value (the default) keeps the `Host` and `Port` of the `[server]` section.
- Any other value replaces the TCP listener. It must be an absolute path of letters, digits and `/ . _ - + @ ~`, because
  Nginx UI writes it into generated Nginx configurations.
- Unix sockets are not supported on Windows, or together with `EnableH3`, which needs UDP. While a socket is configured,
  the settings page refuses to turn on HTTP/3.
- `EnableHTTPS` also applies to the socket. The built-in Nginx UI template and the maintenance configurations then use
  `https://unix:`.

### SocketMode

- Type: `string`
- Default: `0666`

The octal permissions of the socket (environment variable `NGINX_UI_LISTENER_SOCKET_MODE`). A client needs write
permission to connect, and the reverse proxy usually runs as another user, such as `nginx`, so everybody can connect by
default. To restrict access, set a stricter mode such as `0660` and limit the owner and permissions of the parent
directory.

Create the parent directory before you start Nginx UI. With systemd, `RuntimeDirectory=nginx-ui` can manage it. On
startup Nginx UI removes a socket file that an unclean exit left behind. If the socket is still in use, or the path is a
regular file, Nginx UI does not start.

The socket stays open during a graceful restart. To change the socket path or switch between TCP and a socket, stop
Nginx UI completely and start it again: after a graceful restart it keeps the old listener and logs a warning.

A reverse proxy location can use:

```nginx
location / {
    proxy_pass http://unix:/run/nginx-ui/nginx-ui.sock:;
}
```

See the [Nginx proxy example](./nginx-proxy-example) for the headers and the WebSocket configuration. Nginx UI trusts the
forwarded client IP headers of every process that connects to the socket, so give access to trusted local processes only
and let the reverse proxy overwrite these headers. A client that connects without forwarded headers counts as
`127.0.0.1`.

## RunMode

- Type: `string`
- Supported values: `release`, `debug`
- Default: `release` (`debug` up to v3.2.0)

The run mode decides how much Nginx UI logs and what an unexpected error returns. An upgrade does not change a value that
is already in `app.ini`.

| Mode | Log | Response to an unexpected error |
|---|---|---|
| `release` | `Info` and higher | `Server Error`. The details are in the log |
| `debug` | All levels, and every SQL query with its execution time and caller | The text of the error |

The levels are `Debug`, `Info`, `Warn`, `Error`, `Panic` and `Fatal`, in increasing severity.

## EnableHTTPS

- Type: `bool`
- Default: `false`

This option makes Nginx UI serve HTTPS instead of HTTP on its port. It needs `SSLCert` and `SSLKey`. If you change it in
**Preference**, Nginx UI restarts.

If a reverse proxy in front of Nginx UI terminates TLS, you do not need this option.

## SSLCert

- Type: `string`
- Example: `/etc/nginx/ssl/nginx-ui.example.com/fullchain.cer`

The path of the certificate file for `EnableHTTPS`. In **Preference** > **Server** you can pick one of the managed
certificates. The settings page only accepts files in the Nginx configuration directory.

## SSLKey

- Type: `string`
- Example: `/etc/nginx/ssl/nginx-ui.example.com/private.key`

The path of the private key that belongs to `SSLCert`.

## EnableH2

- Type: `bool`
- Default: `false`

This option turns on HTTP/2. It needs `EnableHTTPS`: the settings page refuses HTTP/2 without HTTPS, and a value set in
`app.ini` has no effect.

## EnableH3

- Type: `bool`
- Default: `false`

This option turns on HTTP/3. It needs `EnableHTTPS` in the same way as `EnableH2`.

HTTP/3 listens on the UDP port with the number of `Port`. If it is not available, Nginx UI logs an error and serves the
other protocols without HTTP/3. This is also the case after a graceful restart, until the next full stop and start.

## PayloadMaxBytes

- Type: `int`
- Default: `0`, which is 10 MiB
- Version: `>= v2.6.0`

The largest request body that Nginx UI accepts, in bytes. A negative value removes the limit. Uploads of plugin packages
have a limit of their own.

## DisablePayloadTrim

- Type: `bool`
- Default: `false`
- Version: `>= v3.1.0`

Nginx UI removes spaces and invisible characters at the start and end of submitted text. This option turns that off.

## ShutdownTimeoutSeconds

- Type: `int`
- Default: `0`, which is 15 seconds
- Version: `>= v2.6.0`

How long Nginx UI waits for running requests when it stops, in seconds.

## TrustedProxies

- Type: `[]string`
- Default: empty
- Version: `>= v3.3.0`

Addresses and networks of reverse proxies. Nginx UI combines this list with
[`TrustedProxies` of the `[auth]` section](./config-auth#trustedproxies), so use one of them. We recommend the one in
`[auth]`.

## ReadHeaderTimeoutSeconds

- Type: `int`
- Default: `10`
- Version: `>= v3.3.0`

The time a client has to send the headers of a request, in seconds. A negative value disables the limit.

## IdleTimeoutSeconds

- Type: `int`
- Default: `120`
- Version: `>= v3.3.0`

How long a connection without a running request is kept open, in seconds. WebSocket connections and long responses are not
affected. A reverse proxy in front of Nginx UI should close its idle connections earlier than that. A negative value
disables the limit.

## ReadTimeoutSeconds

- Type: `int`
- Default: `0`, which means no limit
- Version: `>= v3.3.0`

The time a client has to send a whole request, in seconds. A limit also interrupts slow uploads.

## WriteTimeoutSeconds

- Type: `int`
- Default: `0`, which means no limit
- Version: `>= v3.3.0`

The time Nginx UI has to answer a request, in seconds. A limit also interrupts downloads and other long responses, such
as the answers of the assistant.

## Deprecated keys

Up to v2.0.0-beta.36, the following keys belonged to the `[server]` section. On the first start with a later version,
Nginx UI moves the values of an `app.ini` that has `JwtSecret` in this section to the new keys. Use the new keys in new
configurations.

### HttpHost

- Type: `string`
- Replaced by: [`Host`](#host)

### HttpPort

- Type: `int`
- Replaced by: [`Port`](#port)

### JwtSecret

- Type: `string`
- Replaced by: [`App.JwtSecret`](./config-app#jwtsecret)

### NodeSecret

- Type: `string`
- Replaced by: [`Node.Secret`](./config-node#secret)

### HTTPChallengePort

- Type: `int`
- Replaced by: [`Cert.HTTPChallengePort`](./config-cert#httpchallengeport)

### Email

- Type: `string`
- Replaced by: [`Cert.Email`](./config-cert#email)

### Database

- Type: `string`
- Replaced by: [`Database.Name`](./config-database#name)

### StartCmd

- Type: `string`
- Replaced by: [`Terminal.StartCmd`](./config-terminal#startcmd)

### PageSize

- Type: `int`
- Replaced by: [`App.PageSize`](./config-app#pagesize)

### CADir

- Type: `string`
- Replaced by: [`Cert.CADir`](./config-cert#cadir)

### GithubProxy

- Type: `string`
- Replaced by: [`Http.GithubProxy`](./config-http#githubproxy)

### CertRenewalInterval

- Type: `int`
- Replaced by: [`Cert.RenewalInterval`](./config-cert#certrenewalinterval)

### RecursiveNameservers

- Type: `[]string`
- Replaced by: [`Cert.RecursiveNameservers`](./config-cert#recursivenameservers)

### SkipInstallation

- Type: `bool`
- Replaced by: [`Node.SkipInstallation`](./config-node#skipinstallation)

### Name

- Type: `string`
- Replaced by: [`Node.Name`](./config-node#name)

### InsecureSkipVerify

- Type: `bool`
- Replaced by: [`Http.InsecureSkipVerify`](./config-http#insecureskipverify)
