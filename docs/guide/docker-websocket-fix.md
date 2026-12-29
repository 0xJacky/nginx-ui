# WebSocket fix for persisted Docker installations

::: tip Applies to
The official Docker image, when `/etc/nginx` is kept on a volume that an older version of Nginx UI created, and another
reverse proxy in front of the container terminates TLS (Nginx on the host, Cloudflare, Traefik and so on).
:::

## Symptoms

WebSocket connections, such as the terminal and the live log, fail although the rest of the web interface works.

The Nginx inside the container replaced `X-Forwarded-Proto` with its own `$scheme` (`http`). Nginx UI then compares an
`https://` origin with an `http://` address and refuses the connection.

## Automatic fix (recommended)

1. Open **System** > **Self Check**.
2. Find **Bundled nginx-ui.conf has WebSocket reverse-proxy fix**.
3. Click **Attempt to fix**. Nginx UI saves the original as `nginx-ui.conf.bak.<time>` next to the file, changes the file,
   tests the configuration and reloads Nginx.

::: warning If the fix fails
Nginx UI restores the original file from the backup. The error message contains the path of the backup. Use the manual
fix below.
:::

When you update the container, it also replaces an unchanged old version of the file on its own. Self Check only finds
files that you changed.

## Manual fix

Edit `/etc/nginx/conf.d/nginx-ui.conf` in the container:

::: code-group

```nginx [Additions at top of conf.d/nginx-ui.conf]
map $http_x_forwarded_proto $forwarded_proto {
    default $http_x_forwarded_proto;
    ''      $scheme;
}
map $http_x_forwarded_host $forwarded_host {
    default $http_x_forwarded_host;
    ''      $http_host;
}
```

```diff [Replace inside location /]
-        proxy_set_header   X-Forwarded-Proto    $scheme;
-        proxy_set_header   X-Forwarded-Host     $http_host;
+        proxy_set_header   X-Forwarded-Proto    $forwarded_proto;
+        proxy_set_header   X-Forwarded-Host     $forwarded_host;
```

:::

If the `location /` block has no `X-Forwarded-Host` line, add the new one.

Then test and reload Nginx:

```bash
docker exec <container> nginx -t
docker exec <container> nginx -s reload
```

## Opt-out

::: info
Set `NGINX_UI_PRESERVE_BUNDLED_CONF=true` on the container to turn off the automatic replacement at startup. The fix in
Self Check remains available.
:::

If you delete `/etc/nginx/conf.d/nginx-ui.conf`, it stays deleted. The container only copies the bundled files into an
empty `/etc/nginx`.

Set `NGINX_UI_DISABLE_BUNDLED_NGINX=true` when Nginx UI should not run the bundled Nginx at all. The container then does not
initialize `/etc/nginx`, the bundled Nginx stays idle, and Self Check leaves out this check.
