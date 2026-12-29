# Example of Nginx Reverse Proxy

This example publishes Nginx UI, which runs on `http://127.0.0.1:9000/`, on a domain over HTTPS. Requests over HTTP are
redirected.

```mermaid
flowchart LR
  accTitle: Nginx in front of Nginx UI
  accDescr: The browser reaches Nginx over HTTPS on port 443. Nginx passes the requests to Nginx UI on 127.0.0.1 port 9000 on the same server.
  B["Browser"] -->|"HTTPS :443"| N
  subgraph S["Server"]
    N["Nginx"] -->|"HTTP 127.0.0.1:9000"| U["Nginx UI"]:::ui
  end
```

If Nginx UI does not run in the official Docker image, add the address of the reverse proxy to `app.ini` and restart
Nginx UI:

```ini
[auth]
TrustedProxies = 127.0.0.1
```

Without this entry, Nginx UI ignores the forwarded client address, so every visitor counts as `127.0.0.1` in the sign-in
limit and in `IPWhiteList`. Only list proxies you control.

If the proxy is the only way to reach Nginx UI, also set [`Host`](./config-server#host) to `127.0.0.1`.

Replace `<your_server_name>` and the paths of the certificate and the key:

```nginx
server {
    listen          80;
    listen          [::]:80;

    server_name     <your_server_name>;
    return 301 https://$host$request_uri;
}

map $http_upgrade $connection_upgrade {
    default upgrade;
    ''      close;
}

server {
    listen  443       ssl;
    listen  [::]:443  ssl;
    http2   on;

    server_name         <your_server_name>;

    ssl_certificate     /path/to/ssl_cert;
    ssl_certificate_key /path/to/ssl_cert_key;

    location / {
        proxy_set_header    Host                $host;
        proxy_set_header    X-Real-IP           $remote_addr;
        proxy_set_header    X-Forwarded-For     $proxy_add_x_forwarded_for;
        proxy_set_header    X-Forwarded-Proto   $scheme;
        proxy_set_header    X-Forwarded-Host    $http_host;
        proxy_http_version  1.1;
        proxy_set_header    Upgrade             $http_upgrade;
        proxy_set_header    Connection          $connection_upgrade;
        proxy_pass          http://127.0.0.1:9000/;
    }
}
```

The first `server` block redirects HTTP to HTTPS. The second one serves HTTPS and passes the requests to port `9000`.

These headers matter to Nginx UI:

| Header | Purpose |
|---|---|
| `X-Real-IP`, `X-Forwarded-For` | The address of the visitor |
| `Host`, `X-Forwarded-Host`, `X-Forwarded-Proto` | The public address. Nginx UI compares it with the origin of WebSocket connections |
| `Upgrade`, `Connection` | WebSocket connections. The `map` block sets `Connection` to `upgrade` only when the browser asks for it |

To check the result, open **System** > **Self Check**. The **WebSocket** entry must be green.

## Restrict access to Nginx UI

To keep strangers away from the sign in page, use one of these instead of a
secret path. A path ends up in browser histories, logs and bookmarks, and
Nginx UI has no setting for one.

- **Allow only your networks.** List addresses or CIDR networks in
  [`IPWhiteList`](./config-auth.md#ipwhitelist), or apply an
  [access list](./access-lists.md) to the site of Nginx UI, which refuses other
  clients in Nginx already.
- **Reach it through a VPN** and do not publish the site at all.
- **Ask for a client certificate**, for people without a fixed address. Browsers
  without a certificate of your CA get an error page from Nginx:

```nginx
server {
    # ...
    ssl_client_certificate /etc/nginx/ssl/admin-ca.crt;
    ssl_verify_client      on;
}
```

::: warning
Do not put HTTP Basic authentication in front of Nginx UI. Both use the
`Authorization` header: Nginx UI sends its session in it, Nginx reads that as a
wrong Basic password and answers `401`.
:::

## Access log

A browser cannot set headers on a WebSocket connection, so some requests to
`/api/` carry a credential in the query string. The default
`combined` format writes the query string to the access log. We recommend a
format without it for the site of Nginx UI:

```nginx
# Next to the server blocks
log_format nginx_ui '$remote_addr - $remote_user [$time_local] '
                    '"$request_method $uri $server_protocol" '
                    '$status $body_bytes_sent "-" "$http_user_agent"';

# In the server block of Nginx UI
access_log /var/log/nginx/nginx-ui.access.log nginx_ui;
```

`$uri` is the path without the query, and the Referer is left out because it can
hold a query as well. If you do not need an access log for Nginx UI, use
`access_log off;` instead.

The built-in "Nginx UI" template of the site editor adds such a format under a
unique name and writes to the default access log of Nginx. If you copy that site,
rename the format in the copy.

Treat existing access logs that contain query strings as confidential, also where
they are backed up or shipped to another system. The error log can still show the
full request line when a request fails.

### Official Docker image

Since v3.3.1, `conf.d/nginx-ui.conf` in the official Docker image keeps query
strings out of the access log in the same way. It still writes to
`/var/log/nginx/access.log`.

If you mounted `/etc/nginx` with an earlier version, the file in your directory
decides:

- If it is the unchanged `conf.d/nginx-ui.conf` of v1.4.2 or later, it is replaced
  when the container starts with the new image. The old file is kept next to it
  with the extension `.bak.<time>`. This does not happen when
  `NGINX_UI_PRESERVE_BUNDLED_CONF=true` is set.
- If you changed the file, it stays as it is. It keeps logging query strings
  unless you already set the access log of this site yourself.

To check, look for `nginx_ui_docker` in `conf.d/nginx-ui.conf`. If it is missing
and the server block has no `access_log` of its own, add the format yourself, then
test and reload Nginx:

```nginx
# Above the server block
log_format nginx_ui_docker '$remote_addr - $remote_user [$time_local] '
                           '"$request_method $uri $server_protocol" '
                           '$status $body_bytes_sent "-" '
                           '"$http_user_agent" "$http_x_forwarded_for"';

# In the server block
access_log /var/log/nginx/access.log nginx_ui_docker;
```

The new file sets the log for this site itself. If your `nginx.conf` turns the
access log off, sends it elsewhere or uses another format, set that in the server
block, with a format that leaves out the query string. The file then counts as
changed and is no longer replaced. If you copy the file for another site, rename
the format in the copy, because Nginx refuses two formats with the same name.

## Paired nodes behind a path prefix

If a node is published under `/nui/`, configure its URL on the controller as
`https://node.example.com/nui`. Use `location /nui/` with a trailing-slash
`proxy_pass http://127.0.0.1:9000/` so the backend receives `/api/...` rather
than `/nui/api/...`.

Paired HTTP requests and WebSocket handshakes sign the backend path after
removing the configured node URL prefix. The outgoing URL still includes that
prefix. The remaining path, query, method, and body remain authenticated;
forwarded headers do not determine the signed path. Additional proxy rewrites
of the remaining path or query will invalidate the signature.
