# Troubleshooting

Start with [Self Check](#self-check). It finds the most common problems and can repair some of them. If it is green, go to
the section that matches your problem.

## Self Check

Open **System** > **Self Check**. Nginx UI also runs the check when you open the web interface, and shows a red banner in
the header if an entry fails.

- Green: the entry is fine.
- Yellow: Nginx UI works, but you should look at the entry.
- Red: a function does not work. In the install wizard, a red entry blocks the setup.

**Attempt to fix** appears next to entries that Nginx UI can repair. It needs an administrator, and your second factor if
you have one. A repair of `nginx.conf` first saves a copy as `nginx.conf.bak.<number>` next to it. After you fixed something
by hand, click **Recheck**.

### Directories and nginx.conf

| Entry | What it means | Fix |
|---|---|---|
| **Sites directory exists** | `sites-available` or `sites-enabled` is missing in the Nginx configuration directory | **Attempt to fix** creates them |
| **Nginx.conf includes sites-enabled directory** | The `http` block of `nginx.conf` does not include `sites-enabled/*`, so your sites have no effect | **Attempt to fix** adds the line |
| **Conf.d directory exists** | `conf.d` is missing in the Nginx configuration directory | **Attempt to fix** creates it |
| **Nginx.conf includes conf.d directory** | The `http` block of `nginx.conf` does not include `conf.d` | **Attempt to fix** adds the line |
| **Streams directory exists** | `streams-available` or `streams-enabled` is missing. Only checked when Nginx has the stream module | **Attempt to fix** creates them |
| **Nginx.conf includes streams-enabled directory** | The `stream` block of `nginx.conf` does not include `streams-enabled/*`. Only checked with the stream module | **Attempt to fix** adds the line |

If an entry reports **Failed to parse nginx.conf**, `nginx.conf` has a syntax error. Run `nginx -t` on the server and
correct it first.

### Nginx paths

Nginx UI asks Nginx itself for these paths. An entry fails when Nginx is not installed, is not in `$PATH`, or uses other
paths. Set the option in the last column in `app.ini` and restart Nginx UI.

| Entry | What it means | Option |
|---|---|---|
| **Nginx configuration directory exists** | The configuration directory was not found | [`ConfigDir`](./config-nginx#configdir) |
| **Nginx configuration entry file exists** | The configuration was not found | [`ConfigDir`](./config-nginx#configdir), [`ConfigPath`](./config-nginx#configpath) |
| **Nginx PID path exists** | No path of a PID file is known, so Nginx UI cannot tell whether Nginx runs | [`PIDPath`](./config-nginx#pidpath) |
| **Nginx sbin path exists** | The Nginx executable was not found | [`SbinPath`](./config-nginx#sbinpath) |
| **Nginx access log path exists** | The access log does not exist, for example because it is turned off | [`AccessLogPath`](./config-nginx#accesslogpath) |
| **Nginx error log path exists** | The error log does not exist | [`ErrorLogPath`](./config-nginx#errorlogpath) |

### Docker

| Entry | What it means | Fix |
|---|---|---|
| **Docker socket exists** | The official image runs without `/var/run/docker.sock` | Mount the socket, or set `NGINX_UI_IGNORE_DOCKER_SOCKET=true` if you do not need upgrades from the web interface and do not control another container |
| **Bundled nginx-ui.conf has WebSocket reverse-proxy fix** | `conf.d/nginx-ui.conf` is from an older version, and WebSocket connections fail behind another proxy | **Attempt to fix**, or see [Docker WebSocket fix](./docker-websocket-fix) |
| **External Nginx configuration directory is shared** | Nginx runs in another container or on the host, and does not see the files that Nginx UI writes | Mount the same directory at the same path on both sides, writable for Nginx UI. See [Container control](./config-nginx#container-control) |

### Browser

These entries depend on the address in your browser.

| Entry | What it means | Fix |
|---|---|---|
| **WebSocket** | The browser cannot open a WebSocket connection | See [WebSocket connections fail](#websocket-connections-fail) |
| **HTTPS Protocol** (yellow) | You use HTTP on an address other than `localhost`. Passwords are not protected on the network, and passkeys and the clipboard do not work | [Put Nginx UI behind HTTPS](./nginx-proxy-example) |

## The install wizard is locked

| Message | Solution |
|---|---|
| **Installation is not allowed after 10 minutes of system startup, please restart the Nginx UI.** | The setup must be finished within 10 minutes. Restart Nginx UI, for example with `systemctl restart nginx-ui` or `docker restart <container>`, and read the new secret |
| **Install secret has expired** | The same. A restart creates a new secret |
| **Install secret is invalid** | Every start creates a new secret, so an older one no longer works. Read the [current secret](./getting-started#getting-the-install-secret) again |
| **Please resolve all issues before proceeding with installation** | An entry of the system check is red. See [Self Check](#self-check) |

## I cannot sign in

| What you see | Cause and solution |
|---|---|
| **Password incorrect** | The username or the password is wrong. An administrator can set a new password in **Manage Users**. For the first account, use the [reset-password command](./reset-password) |
| **User banned** | The account is disabled. An administrator can enable it again. For the first account, `reset-password` also enables it |
| `Max attempts` | Your address failed too often, by default 10 times in 10 minutes. Wait until the time is over, or let an administrator remove the address in **Preference** > **Auth** > **Banned IPs** |
| **This account can only sign in through single sign-on** | Use the button of your identity provider on the sign-in page |
| The code of the authenticator app is refused | Check the clock of the server and of your phone. Without a working device, use a recovery code. If you lost both, see [Resetting lost credentials](./mfa#resetting-lost-credentials) |
| An error `403` on every request | Your address is not in [`IPWhiteList`](./config-auth#ipwhitelist). Requests from `127.0.0.1` are always allowed, so you can connect through an SSH tunnel and correct the list |

If everybody is banned at the same time, Nginx UI sees all visitors with the address of the reverse proxy. Add the proxy to
[`TrustedProxies`](./config-auth#trustedproxies).

## WebSocket connections fail

The terminal, the live log and the live values of the dashboard need WebSocket connections. If the pages open but stay
empty or lose the connection, check these points in order:

1. The reverse proxy forwards the `Upgrade` and `Connection` headers and uses HTTP/1.1. Compare your configuration with the
   [Nginx proxy example](./nginx-proxy-example).
2. The reverse proxy forwards the public address in `Host`, `X-Forwarded-Host` and `X-Forwarded-Proto`. Nginx UI refuses a
   connection when this address differs from the one in the browser, for example `http` instead of `https`, or without the
   port.
3. With the official Docker image behind another proxy, apply the [Docker WebSocket fix](./docker-websocket-fix).
4. If the proxy cannot forward the public address, add it to
   [`WebSocketTrustedOrigins`](./config-http#websockettrustedorigins).
5. A CDN or firewall in front of the server allows WebSocket connections.

To find out whether the proxy is the cause, open Nginx UI directly on its port and run Self Check there.

## Nginx does not test, reload or restart

Nginx UI shows the output of Nginx. The line with `[emerg]` names the file and the line of the problem. You get the same
output on the server with `nginx -t`.

| Output | Cause and solution |
|---|---|
| `[emerg] ... in /etc/nginx/...:12` | A mistake in this file and line. Correct it in the editor |
| `bind() to 0.0.0.0:80 failed (98: Address already in use)` | Another program uses the port. Find it with `ss -ltnp`. If it uses the port on one address only, set a [listen address](./config-nginx#listen-address) |
| `cannot load certificate` | The file is missing or cannot be read. Check the certificate of the site |
| `host not found in upstream` | Nginx cannot resolve the name of a proxy target. Check the name and the DNS of the server, or let an upstream group [look it up while Nginx runs](./upstreams#servers-with-a-domain-name) |
| `Permission denied` | Nginx UI does not run with enough rights. The installation script runs it as `root` |
| `start-stop-daemon` was not found | [`RestartCmd`](./config-nginx#restartcmd) calls a program that this system does not have. If systemd manages Nginx, remove the option or set it to `systemctl restart nginx`. If Nginx runs in another container, set a command that works there |
| No default way to restart Nginx was found on this system | The system has no `start-stop-daemon`, and Nginx UI found no systemd unit that runs this Nginx. Check [`PIDPath`](./config-nginx#pidpath) and [`SbinPath`](./config-nginx#sbinpath), or set [`RestartCmd`](./config-nginx#restartcmd). If Nginx was started by hand, stop it and run `systemctl start nginx` |
| **Nginx Control** shows **Stopped** although Nginx runs | The PID file is wrong. Set [`PIDPath`](./config-nginx#pidpath) |
| `systemctl status nginx` reports a stopped Nginx after a restart in Nginx UI | Set `RestartCmd` to `systemctl restart nginx` |

A reload of a stopped Nginx starts it. If Nginx was reloaded but a new listen address does not work, restart it.

## A site does not respond

1. The site is **Enabled** in **Manage Sites**.
2. **Nginx.conf includes sites-enabled directory** is green in Self Check.
3. The domain points to this server, and the firewall allows ports 80 and 443. In Docker, both ports are published.
4. The error log of Nginx shows no message for the request. See [Logs](./logs).

## Find the logs

Nginx UI writes its log to the console, and the service manager stores it.

| Installation | Command |
|---|---|
| Linux script with systemd | `journalctl -u nginx-ui -n 200` |
| Docker | `docker logs --tail 200 <container>` |
| Kubernetes | `kubectl logs -n nginx-ui deployment/nginx-ui` |
| Homebrew | `tail -n 200 $(brew --prefix)/var/log/nginx-ui.log $(brew --prefix)/var/log/nginx-ui.err.log` |
| OpenWrt | `logread -e nginx-ui` |
| Windows and executable | The window in which Nginx UI runs |

The web interface only shows `Server Error` for unexpected errors. The log contains the details. For more output, set
[`RunMode`](./config-server#runmode) to `debug` and restart Nginx UI. Set it back afterwards, because this mode logs all
database queries.

The logs of Nginx are separate files, see [Logs](./logs).

## Report a problem

Search the [existing issues](https://github.com/0xJacky/nginx-ui/issues) first. If your problem is new, open an issue with:

- the version of Nginx UI from **System** > **About**, and the output of `nginx -V`
- the operating system, the architecture and the installation method
- the browser
- the steps that lead to the problem, what you expected and what happened
- the red entries of Self Check
- the lines of the log from the time of the problem

::: warning
Issues are public. Remove passwords, tokens, the secrets in `app.ini`, private keys, and domains and addresses you do not
want to share. Report security problems as described in the
[security policy](https://github.com/0xJacky/nginx-ui/security/policy), not in an issue.
:::

## Related

- [Getting started](./getting-started)
- [Nginx settings](./config-nginx)
- [Nginx proxy example](./nginx-proxy-example)
- [Reset password](./reset-password)
