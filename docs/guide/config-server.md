# Server

The server section of the Nginx UI configuration deals with various settings that control the behavior and operation of
the Nginx UI server. In this section, we will discuss the available options, their default values, and their purpose.

## Host
- Type: `string`
- Version: `>= v2.0.0-beta.37`
- Default：`0.0.0.0`

The hostname on which the Nginx UI server listens for incoming HTTP requests.
Changing the default hostname can be useful for improving the security of Nginx UI.

## Port
- Type: `uint`
- Version: `>= v2.0.0-beta.37`
- Default: `9000`

This option is used to configure the port on which the Nginx UI server listens for incoming
HTTP requests. Changing the default port can be useful for avoiding port conflicts or enhancing security.

## Unix domain socket

To listen only on a Unix domain socket instead of TCP, configure the optional
`UnixSocket` key in the **`[listener]` section**:

```ini
[listener]
UnixSocket = /run/nginx-ui/nginx-ui.sock
```

The equivalent environment variable is `NGINX_UI_LISTENER_UNIX_SOCKET`. An empty
value (the default) keeps the existing `[server]` `Host` and `Port` behavior. A
nonempty value must be an absolute path and replaces the TCP listener. The path
may only contain letters, digits and `/ . _ - + @ ~`, because it is written as a
literal upstream into generated Nginx configurations. This mode is not supported
on Windows or with `EnableH3`, which requires UDP; the settings API rejects
enabling HTTP/3 while a Unix socket is configured. `EnableHTTPS` still applies to
the socket, and the built-in Nginx UI template and maintenance configurations use
`https://unix:` accordingly.

### SocketMode

- Type: `string`
- Default: `0666`

Octal permission bits applied to the socket right after it is bound (environment
variable `NGINX_UI_LISTENER_SOCKET_MODE`). Connecting to a Unix socket requires
write permission, and the reverse proxy usually runs as another user (for example
the `nginx` worker user), so the default is world-writable. Restrict access with a
stricter mode such as `0660` together with the parent directory's ownership and
permissions.

Create the parent directory before starting Nginx UI. For systemd deployments,
`RuntimeDirectory=nginx-ui` can manage it. On startup Nginx UI removes a leftover
socket file from an unclean exit when nothing is listening on it; a socket that is
still in use, or a regular file at that path, aborts startup with an error.

The socket stays bound through graceful application handover and is removed when
the owning parent process shuts down. Changing the transport or socket path
requires a full stop and start of Nginx UI: a graceful reload keeps the parent's
existing listener, and the restarted program logs a warning and keeps using it
until the next full restart.

A reverse proxy location can use:

```nginx
location / {
    proxy_pass http://unix:/run/nginx-ui/nginx-ui.sock:;
}
```

See the [reverse-proxy guide](./nginx-proxy-example.md) for headers and WebSocket
configuration. Unix socket peers are trusted for forwarded client IP headers, so
restrict socket access to trusted local processes and configure the reverse proxy
to overwrite those headers. A client that connects to the socket directly without
forwarded headers is treated as `127.0.0.1`, the same as a direct loopback TCP
client.

## RunMode

- Type: `string`
- Supported value: `release`，`debug`
- Default: `release` (`debug` up to v3.2.0)

This option is used to configure the running mode of the Nginx UI server, which mainly affects the level of log printing.
In `release` mode, the response to an unexpected error is also just `Server Error`, while `debug` mode returns the text of
the error. The log has the details in both modes. A value that is already in `app.ini` is not changed by an upgrade.

The log level of Nginx UI is divided into 6 levels: `Debug`, `Info`, `Warn`, `Error`, `Panic` and `Fatal`. These log levels increase in severity.

When using the `debug` mode, Nginx UI will print SQL and its execution time and caller on the console, and the log of `Debug` level or higher will also be printed.

When using the `release` mode, Nginx UI will not print the execution time and caller of SQL on the console, and only the log of `Info` level or higher will be printed.

## EnableHTTPS

- Type: `bool`
- Default: `false`

This option is used to enable HTTPS support for the Nginx UI server. When enabled, the server will listen for HTTPS requests in addition to HTTP requests.

## EnableH2

- Type: `bool`
- Default: `false`

This option is used to enable HTTP/2 support for the Nginx UI server. 

::: warning
HTTP/2 requires HTTPS to be enabled. If you enable HTTP/2 without enabling HTTPS, the server will return an error during startup.
:::

## EnableH3

- Type: `bool`
- Default: `false`

This option is used to enable HTTP/3 support for the Nginx UI server.

::: warning
HTTP/3 requires HTTPS to be enabled. If you enable HTTP/3 without enabling HTTPS, the server will return an error during startup.
:::

HTTP/3 listens on the UDP port with the number of `Port`. If it is not available, Nginx UI logs an error and serves the
other protocols without HTTP/3. This is also the case after a graceful restart, until the next full stop and start.

## ReadHeaderTimeoutSeconds

- Type: `int`
- Default: `10`
- Version: `> v3.2.0`

The time a client has to send the headers of a request, in seconds. A negative value disables the limit.

## IdleTimeoutSeconds

- Type: `int`
- Default: `120`
- Version: `> v3.2.0`

How long a connection without a running request is kept open, in seconds. WebSocket connections and long responses are not
affected. A reverse proxy in front of Nginx UI should close its idle connections earlier than that. A negative value
disables the limit.

## HttpHost
- Type: `string`
- Default：`0.0.0.0`

::: warning
Deprecated in `v2.0.0-beta.37`, please use `Host` instead.
:::

The hostname on which the Nginx UI server listens for incoming HTTP requests.
Changing the default hostname can be useful for improving the security of Nginx UI.

## HttpPort
- Type: `int`
- Default: `9000`

::: warning
Deprecated in `v2.0.0-beta.37`, please use `Port` instead.
:::

This option is used to configure the port on which the Nginx UI server listens for incoming
HTTP requests. Changing the default port can be useful for avoiding port conflicts or enhancing security.


## JwtSecret
- Type: `string`

::: warning
Deprecated in `v2.0.0-beta.37`, please use `App.JwtSecret` instead.
:::

This option is used to configure the key used by the Nginx UI server to generate JWT.

JWT is a standard for verifying user identity. It can generate a token after the user logs in, and then use the token to verify the user's identity in subsequent requests.

If you use the one-click installation script to deploy Nginx UI, the script will generate a UUID value and set it as the value of this option.

## NodeSecret
- Type: `string`
- Version: `>= v2.0.0-beta.24, <= 2.0.0-beta.36`

::: warning
Deprecated in `v2.0.0-beta.37`, please use `Node.Secret` instead.
:::

This secret is used to authenticate the communication between the Nginx UI servers.
Also, you can use this secret to access the Nginx UI API without a password.

## HTTPChallengePort

- Type: `int`
- Default: `9180`

::: warning
Deprecated in `v2.0.0-beta.37`, please use `Cert.HTTPChallengePort` instead.
:::

This option is used to set the port for backend listening in the HTTP01 challenge mode when obtaining Let's Encrypt
certificates. The HTTP01 challenge is a domain validation method used by Let's Encrypt to verify that you control the
domain for which you're requesting a certificate.

## Email
- Type: `string`

::: warning
Deprecated in `v2.0.0-beta.37`, please use `Cert.Email` instead.
:::

When obtaining a Let's Encrypt certificate, this option is used to set your email address.
Let's Encrypt will use your email address to notify you of the expiration date of your certificate.

## Database

- Type: `string`
- Default: `database`

::: warning
Deprecated in `v2.0.0-beta.37`, please use `Database.Name` instead.
:::

This option is used to set the name of the sqlite database used by Nginx UI to store its data.

## StartCmd

- Type: `string`
- Default: `login`

::: warning
Deprecated in `v2.0.0-beta.37`, please use `Terminal.StartCmd` instead.
:::

This option is used to set the start command of the web terminal.

::: warning
For security reason, we use `login` as the start command, so you have to log in via the default authentication method of
the Linux. If you don't want to enter your username and password for verification every time you access the web
terminal, please set it to `bash` or `zsh` (if installed).
:::

## PageSize

- Type: `int`
- Default: 10

::: warning
Deprecated in `v2.0.0-beta.37`, please use `App.PageSize` instead.
:::

This option is used to set the page size of list pagination in the Nginx UI. Adjusting the page size can help in
managing large amounts of data more effectively, but a too large number can increase the load on the server.

## CADir

- Type: `string`

::: warning
Deprecated in `v2.0.0-beta.37`, please use `Cert.CADir` instead.
:::

When applying for a Let's Encrypt certificate, we use the default CA address of Let's Encrypt. If you need to debug or
obtain certificates from other providers, you can set CADir to their address.

::: tip
Please note that the address provided by
CADir needs to comply with the `RFC 8555` standard.
:::

## GithubProxy

- Type: `string`
- Suggestion: `https://cloud.nginxui.com/`

::: warning
Deprecated in `v2.0.0-beta.37`, please use `Http.GithubProxy` instead.
:::

For users who may experience difficulties downloading resources from GitHub (such as in mainland China), this option
allows them to set a proxy for github.com to improve accessibility.

## CertRenewalInterval

- Version：`>= v2.0.0-beta.22, <= 2.0.0-beta.36`
- Type: `int`
- Default value: `7`

::: warning
Deprecated in `v2.0.0-beta.37`, please use `Cert.CertRenewalInterval` instead.
:::

This option is used to set the automatic renewal interval of the Let's Encrypt certificate.
By default, Nginx UI will automatically renew the certificate every 7 days.

## RecursiveNameservers

- Version：`>= v2.0.0-beta.22, <= 2.0.0-beta.36`
- Type: `[]string`
- Example: `8.8.8.8:53,1.1.1.1:53`

::: warning
Deprecated in `v2.0.0-beta.37`, please use `Cert.RecursiveNameservers` instead.
:::

This option is used to set the recursive nameservers used by
Nginx UI in the DNS challenge step of applying for a certificate.
If this option is not configured, Nginx UI will use the nameservers settings of the operating system.

## SkipInstallation

- Version：`>= v2.0.0-beta.23, <= 2.0.0-beta.36`
- Type: `bool`
- Default value: `false`

::: warning
Deprecated in `v2.0.0-beta.37`, please use `Node.SkipInstallation` instead.
:::

You can skip the installation of the Nginx UI server by setting this option to `true`.
This is useful when you want to deploy Nginx UI to multiple servers with
the same configuration file or environment variables.

By default, if you enabled the skip installation mode without setting the `JWTSecret` and `NodeSecret` options
in the server section, Nginx UI will generate a random UUID value for these two options.

Plus, if you don't set the `Email` option also in the server section,
Nginx UI will not create a system initial acme user, this means you can't apply for an SSL certificate in this server.

## Name

- Version：`>= v2.0.0-beta.23, <= 2.0.0-beta.36`
- Type: `string`

::: warning
Deprecated in `v2.0.0-beta.37`, please use `Http.InsecureSkipVerify` instead.
:::

Use this option to customize the name of local server to be displayed in the environment indicator.

## InsecureSkipVerify

- Version：`>= v2.0.0-beta.30, <= 2.0.0-beta.36`
- Type: `bool`

::: warning
Deprecated in `v2.0.0-beta.37`, please use `Http.InsecureSkipVerify` instead.
:::

This option is used to skip the verification of the certificate of servers when Nginx UI sends requests to them.

