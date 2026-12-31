# Nginx

This section covers the paths, log files and control commands of the Nginx instance that Nginx UI manages.

You can change the listen addresses, the stub status port and the maintenance page in **Preference** > **Nginx**. The
paths and commands are read-only there: set them in the `[nginx]` section of `app.ini` or with an
[environment variable](./env#nginx), then restart Nginx UI.

```ini
[nginx]
ConfigDir       = /etc/nginx
LogDirWhiteList = /var/log/nginx,/var/log/sites
RestartCmd      = systemctl restart nginx
```

::: tip Tip
Starting from Nginx UI v2.0.0-beta.3, we have renamed the `nginx_log` configuration item to `nginx`.
:::

## Logs

### AccessLogPath

- Type: `string`

This option sets the path of the default access log, which you can view in the log viewer.

If it is empty, Nginx UI takes the path from the output of `nginx -V`. If that is not a regular file, it takes the path
from the output of `nginx -T`.

### ErrorLogPath

- Type: `string`

This option sets the path of the default error log. If it is empty, Nginx UI looks for the path in the same way as for
`AccessLogPath`.

### LogDirWhiteList

- Type: `[]string`
- Version: `>= v2.0.0-beta.36`
- Example: `/var/log/nginx,/var/log/sites`

This option lists additional directories from which logs can be read.

The directories of `AccessLogPath` and `ErrorLogPath` and the Nginx prefix are always allowed. Nginx UI refuses to open a
log anywhere else, so add the directory if your sites write their logs to another place.

## Service Monitoring and Control

In this section, we will introduce configuration options in Nginx UI for monitoring and controlling Nginx services.

### ConfigDir
- Type: `string`

This option sets the path of the Nginx configuration directory, which contains `sites-available`, `sites-enabled` and
`conf.d`.

If it is empty, Nginx UI takes the directory from the output of `nginx -V`, and `/etc/nginx` if the output does not
contain it.

### ConfigPath
- Type: `string`
- Environment Variable: `NGINX_UI_NGINX_CONFIG_PATH`
- Example: `/etc/nginx/nginx.conf`

This option sets the path of the main configuration file. If it is empty, Nginx UI takes the path from the output of
`nginx -V`, and `nginx.conf` in the configuration directory if the output does not contain it.

### PIDPath
- Type: `string`

This option sets the path of the Nginx PID file. Nginx UI uses this file to find out whether Nginx is running.

If it is empty, Nginx UI takes the path from the output of `nginx -V` or `nginx -T`, and then looks for
`/var/run/nginx.pid`, `/run/nginx.pid` and `/tmp/nginx.pid`.

### SbinPath
- Type: `string`
- Version: `>= v2.1.10`

This option sets the path of the Nginx executable. If it is empty, Nginx UI looks for `nginx` in `$PATH`.

### TestConfigCmd
- Type: `string`
- Default: `nginx -t`

This option is used to set the command for testing the Nginx configuration.

### ReloadCmd
- Type: `string`
- Default: `nginx -s reload`

This option is used to set the command for reloading the Nginx configuration.

### RestartCmd
- Type: `string`

This option sets the command that restarts Nginx. Nginx UI also uses it when you reload Nginx while it is not running.

::: tip Tip
On systems with `start-stop-daemon`, such as Debian and Ubuntu, set this option to `nginx -t && systemctl restart nginx` if
systemd manages Nginx. Otherwise systemd does not know the state of Nginx after a restart from Nginx UI. On other systems
with systemd, leave it empty.
:::

If this option is empty, Nginx UI stops a running Nginx with:

```bash
start-stop-daemon --stop --quiet --oknodo --retry=TERM/30/KILL/5 --pidfile $PID
```

Then it starts Nginx with:

```bash
start-stop-daemon --start --quiet --pidfile $PID --exec $SBIN_PATH
```

If it does not find the Nginx executable, it runs `nginx` instead.

Systems such as AlmaLinux, Rocky Linux, RHEL and Fedora do not have `start-stop-daemon`. There, Nginx UI tests the
configuration and then restarts the systemd unit of Nginx with `systemctl restart`, if all of these are true:

- systemd runs the system.
- The unit starts the Nginx executable that Nginx UI uses, see [`SbinPath`](#sbinpath).
- Nginx is stopped, or its PID file names the main process of this unit, see [`PIDPath`](#pidpath).

A running Nginx can belong to a unit with any name. For a stopped Nginx, only `nginx.service` is used. Nginx UI needs the
right to restart the unit, so run it as `root`. If the unit starts Nginx with another configuration file, set
[`TestConfigCmd`](#testconfigcmd) so that the same file is tested. This applies only to an Nginx on the same system, not to
one in another container.

In all other cases without `start-stop-daemon`, for example on macOS and Windows, a restart fails and leaves Nginx as it
is until you set this option. For an Nginx on the same system, **Preference** > **Nginx** then shows **Not set** for the
restart command.

In the official Docker image, an empty value means `nginx -s stop`: the process supervisor of the image starts Nginx again.
Do not set a command that starts Nginx itself there.

::: tip Host via SSH mode
In Host via SSH mode, a non-empty `TestConfigCmd`, `ReloadCmd` or `RestartCmd` is run on the host through `/bin/sh -c` as the SSH user. When they are empty, Nginx UI tests with the host nginx binary and reloads or restarts through systemd or launchd instead. See [Manage Host Nginx from Docker](manage-host-nginx-from-docker.md).
:::

### StubStatusPort
- Type: `uint`
- Default: `51820`
- Version: `>= v2.0.0-rc.6`

This option is used to set the port for the Nginx stub status module. The stub status module provides basic status information about Nginx, which is used by Nginx UI to monitor the server's performance.

::: tip Tip
Make sure the port you set is not being used by other services.
:::

## Listen Address

These options set the address that the `listen` directives generated by Nginx UI bind to: the default site template, the quick setup, the server added when HTTPS is enabled, the "Enable TLS" switch and ingresses. You can set them in **Preference** > **Nginx**, which suggests the addresses of the network interfaces when Nginx runs on the same machine as Nginx UI.

They are useful on a host with several addresses where another service holds port 80 or 443 on one of them. A wildcard `listen 443 ssl;` would then fail to bind with `Address already in use`, while `listen 192.0.2.10:443 ssl;` only takes the port on the address of Nginx.

Existing sites are not changed: the settings only apply to the servers Nginx UI generates afterwards.

::: warning Warning
When any server on a port still listens on the wildcard address of an address family, `listen 443 ssl;` for IPv4 or `listen [::]:443 ssl;` for IPv6, Nginx binds only the wildcard socket for that port and family and serves the specific addresses of that family from it (see the `bind` parameter of [`listen`](https://nginx.org/en/docs/http/ngx_http_core_module.html#listen)). IPv4 and IPv6 are handled separately: a remaining `listen 443 ssl;` keeps the IPv4 conflict but does not affect `ListenIPv6`. Existing sites and the default server shipped by your distribution therefore need the configured address as well, e.g. `listen 192.0.2.10:80;`.
:::

::: tip Tip
Nginx applies a new bind address on a restart, not on a reload, when the same port was bound to the wildcard address before.
:::

### ListenIPv4
- Type: `string`
- Default: empty
- Environment Variable: `NGINX_UI_NGINX_LISTEN_IPV4`
- Example: `192.0.2.10`

The IPv4 address of the generated `listen` directives, e.g. `listen 192.0.2.10:80;` and `listen 192.0.2.10:443 ssl;`. When it is empty, they listen on all IPv4 addresses: `listen 80;` and `listen 443 ssl;`.

### ListenIPv6
- Type: `string`
- Default: empty
- Environment Variable: `NGINX_UI_NGINX_LISTEN_IPV6`
- Example: `2001:db8::10`

The IPv6 address of the generated `listen` directives, e.g. `listen [2001:db8::10]:80;`. When it is empty, they listen on all IPv6 addresses: `listen [::]:80;` and `listen [::]:443 ssl;`.

## Maintenance Page

### MaintenanceDir
- Type: `string`
- Default: `/etc/nginx/maintenance`
- Environment Variable: `NGINX_UI_NGINX_MAINTENANCE_DIR`

This option is used to set the directory that Nginx UI reads custom maintenance page templates from. If it is empty, `/etc/nginx/maintenance` is used.

### MaintenanceTemplate
- Type: `string`
- Environment Variable: `NGINX_UI_NGINX_MAINTENANCE_TEMPLATE`
- Example: `maintenance.html`

This option is used to select a custom HTML template for the Nginx UI maintenance page. You can set it through the environment variable or in **Preference** > **Nginx**.

Only the file name is used. Path components in the configured value are ignored, and the template is loaded from the maintenance directory in the following order:

1. `<MaintenanceDir>/<site name>.<filename>`, the template dedicated to the site under maintenance;
2. `<MaintenanceDir>/<filename>`, the generic template shared by all sites.

For example, with `MaintenanceTemplate=maintenance.html`, the site `example.com` first tries `/etc/nginx/maintenance/example.com.maintenance.html`, then falls back to `/etc/nginx/maintenance/maintenance.html`.

If this option is empty, no file can be read, or the files are empty, Nginx UI falls back to the built-in maintenance page template.

For Docker deployments, mount a host directory to the maintenance directory and put your template files there:

```yaml
services:
  nginx-ui:
    image: uozi/nginx-ui:latest
    volumes:
      - ./maintenance:/etc/nginx/maintenance
    environment:
      - NGINX_UI_NGINX_MAINTENANCE_TEMPLATE=maintenance.html
```

### MaintenanceHost
- Type: `string`
- Default: empty
- Version: `>= v2.6.0`
- Environment Variable: `NGINX_UI_NGINX_MAINTENANCE_HOST`
- Example: `http://192.0.2.20:9000`

This option sets the server that delivers the maintenance page. If it is empty, Nginx fetches the page from this Nginx UI
instance on the local machine. Set it when Nginx reaches Nginx UI at another address, for example from another container.

The value is `http://` or `https://`, a host name or IP address, and an optional port. A path is not allowed.

### MaintenanceBypassIP
- Type: `string`
- Default: empty
- Version: `>= v2.6.0`
- Environment Variable: `NGINX_UI_NGINX_MAINTENANCE_BYPASS_IP`
- Example: `203.0.113.10`

Requests from this IPv4 or IPv6 address still reach the original site while it is in maintenance mode, so you can test
your changes. Only a single address is supported.

## Container Control

In this section, we will introduce configuration options in Nginx UI for controlling Nginx services running in another Docker container.

<Diagram name="two-containers" />

### ContainerName
- Type: `string`
- Version: `>= v2.0.0-rc.6`

This option is used to specify the name of the Docker container where Nginx is running.

If this option is empty, Nginx UI will control the Nginx service on the local machine or within the current container.

If this option is not empty, Nginx UI will control the Nginx service running in the specified container.

::: tip Tip
If you are using the official Nginx UI container and want to control Nginx in another container, you must map the host's docker.sock to the Nginx UI container.

For example: `-v /var/run/docker.sock:/var/run/docker.sock`

Nginx UI reads and writes Nginx configuration and log files through its own filesystem. Mount the same configuration and log directories at the same paths in both containers. The configuration mount must be writable in the Nginx UI container; it can remain read-only in the Nginx container. Mapping `docker.sock` and setting `ContainerName` only route status checks and control commands to the other container.
:::

## Host SSH Control

For deployments where Nginx UI runs in a Docker container but Nginx is installed natively on the host machine, Nginx UI provides a third control mode that uses SSH for command execution and either SFTP or bind-mounts for file I/O. Linux systemd services and macOS Homebrew launchd services are supported.

### Constraints

::: warning Constraints
- **Same-host only**: the Nginx UI container and the target nginx process must be on the same physical/virtual machine. For multi-host management, see [Manage Multi-Host Nginx with Cluster](manage-multi-host-nginx-with-cluster.md).
- On Linux, nginx must be managed by systemd and the SSH user must be allowed to invoke a narrow command set through passwordless `sudo -n`.
- On macOS, nginx must run as a Homebrew user service. The configured SSH user must be the login user that owns `homebrew.mxcl.nginx`; sudo is not used.
:::

### Quick start

1. From the Web UI, go to **Preference** > **Nginx**, select **Host via SSH** as the **Nginx Control Mode**, and open the setup wizard.
2. Follow the five-step wizard (**SSH Target**, **Trust & Test**, **Detect Platform**, **Access & Install**, **Verify**): choose or generate a keypair, trust the host key and test the connection, detect the service manager and nginx paths, pick the file access mode and apply the generated container and host snippets, then run the verification.
3. Once all checks pass, save the configuration.

Alternatively, use the CLI:

```bash
nginx-ui host-setup print --host-address host.docker.internal:22 --host-user nginxui --access-mode sftp
nginx-ui host-setup test
```

### Configuration fields

These keys belong to the `[nginx]` section of `app.ini`. They exist since v2.6.0, `SbinPath` since v2.1.10.

| Key | Description |
|---|---|
| `HostMode` | Set to `ssh` to enable this mode |
| `HostAccessMode` | `sftp` or `mounted`. Required in SSH mode: whether the container reaches the host nginx files over SFTP or through bind mounts |
| `HostKeySource` | `generated`, `existing` or `provided`: where the SSH private key comes from. When empty, `generated` for the default key path and `existing` for any other |
| `HostAddress` | Remote `host:port` |
| `HostUser` | SSH user on the host |
| `HostPrivateKeyPath` | Private key path inside the container. Default `/etc/nginx-ui/host_key` |
| `HostKnownHostsPath` | known_hosts allow-list path inside the container. Default `/etc/nginx-ui/known_hosts` |
| `HostSudoPrefix` | Prefix used for privileged commands. Default `sudo -n`. Not used with launchd |
| `HostServiceManager` | `systemd` (default) or `launchd` |
| `HostSystemdUnitName` | Default `nginx.service` |
| `HostSystemctlPath` | Default `/bin/systemctl` |
| `HostLaunchdService` | Default `homebrew.mxcl.nginx` |
| `HostLaunchctlPath` | Default `/bin/launchctl` |
| `HostConfigDir` | Host-side nginx config directory |
| `HostLogDir` | Host-side nginx log directory |
| `SbinPath` | Optional in SSH mode: the nginx binary on the host. When empty, Nginx UI resolves the service manager default (`/usr/sbin/nginx` for systemd, `/opt/homebrew/opt/nginx/bin/nginx` for launchd) and stores it when the control settings are saved. The generated sudoers allow-list matches the resolved path exactly |

See also: [Manage Host Nginx from Docker](manage-host-nginx-from-docker.md) and [Manage Multi-Host Nginx with Cluster](manage-multi-host-nginx-with-cluster.md).
