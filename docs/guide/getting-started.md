# Getting Started

This page takes you from nothing to the first sign-in:

1. [Choose an installation method](#installation) and install Nginx UI.
2. [Get the install secret](#getting-the-install-secret).
3. [Finish the install wizard](#finish-the-install-wizard) within 10 minutes of the start.
4. [Set up two-factor authentication](#two-factor-authentication-on-the-first-sign-in) at the first sign-in.
5. [Create your first site](./first-site).

## Try It Now

You can try Nginx UI without an installation in the [demo](https://demo.nginxui.com).

- Username: `admin`
- Password: `admin`

## Before Use

Skip this section if you use the Docker image, which is already set up this way.

Nginx UI follows the directory layout of Debian. It saves sites in `sites-available` in the Nginx configuration directory
and links the enabled ones from `sites-enabled`. If your `nginx.conf` does not include these directories, which is common
outside Debian and Ubuntu, add them to the `http` block:

```nginx
http {
    # ...
    include /etc/nginx/conf.d/*.conf;
    include /etc/nginx/sites-enabled/*;
}
```

The install wizard also checks this and can add the lines for you.

## Installation

| Your system | Method |
|---|---|
| Linux, to manage the Nginx on the host | [Installation script](./install-script-linux) |
| Docker, with an Nginx in the container | [Docker image](#install-with-docker) |
| macOS or Linux with Homebrew | [Homebrew](./install-homebrew) |
| Windows | [Winget](./install-winget) |
| Kubernetes | [Helm chart](./install-kubernetes) |
| OpenWrt 25.12 or newer | [APK repository](./install-openwrt) |
| Unraid | [Community Applications template](./install-unraid) |
| Other cases | [Download a release](https://github.com/0xJacky/nginx-ui/releases/latest) and [run the executable](#run-executable-directly), or [build it yourself](./build) |

Except with the Docker image, Nginx itself must already be installed.

## Install with Homebrew

```bash
brew install 0xjacky/tools/nginx-ui
brew services start nginx-ui
```

Nginx UI listens on port `9000`. For the paths, updates and removal, see [Install with Homebrew](./install-homebrew).

## Install with Docker

The image [uozi/nginx-ui](https://hub.docker.com/r/uozi/nginx-ui) is based on the official Nginx image and contains Nginx
and Nginx UI. It can replace the Nginx on the host.

::: tip
To manage an Nginx that runs on the host, use the [installation script](./install-script-linux), or connect the container
to it as described in [Manage host Nginx from Docker](./manage-host-nginx-from-docker).
:::

```mermaid
flowchart LR
  accTitle: Inside the official image
  accDescr: The browser uses the host ports 8080 and 8443, which lead to Nginx on ports 80 and 443 in the container. Nginx passes requests to Nginx UI on port 9000 and also serves your own sites.
  B["Browser"] -->|"host ports<br/>8080, 8443"| N
  subgraph C["Container"]
    N["Nginx<br/>:80, :443"] --> U["Nginx UI<br/>:9000"]:::ui
    N --> S["Your sites"]
  end
```

### Docker Deploy Example

```bash
docker run -dit \
  --name=nginx-ui \
  --restart=always \
  -e TZ=Etc/UTC \
  -v /srv/nginx:/etc/nginx \
  -v /srv/nginx-ui:/etc/nginx-ui \
  -v /var/www:/var/www \
  -v /var/run/docker.sock:/var/run/docker.sock \
  -p 8080:80 -p 8443:443 \
  uozi/nginx-ui:latest
```

Open `http://<your_server_ip>:8080`. Inside the container, Nginx listens on ports `80` and `443` and passes requests on
port `80` to Nginx UI. To let it serve your sites on the standard ports, publish `80:80` and `443:443` instead.

| Mount | Purpose |
|---|---|
| `/etc/nginx` | The Nginx configuration. The directory must be empty at the first start, so that the container can fill it |
| `/etc/nginx-ui` | `app.ini`, the database, the install secret and the plugins. Always keep it on a volume |
| `/var/www` | Static files of your sites |
| `/var/run/docker.sock` | Lets Nginx UI upgrade its container and control Nginx in another container |

::: warning
Access to the Docker socket is equal to root access to the host. If you do not need these functions, leave the mount out
and add `-e NGINX_UI_IGNORE_DOCKER_SOCKET=true`. Without this variable, the missing socket fails the system check and
blocks the install wizard.
:::

The image bundles the official DNS-01 plugin and installs it on the first start.

## Run Executable Directly

Run the executable by hand only for tests. For permanent use, set it up as a service or use the
[installation script](./install-script-linux).

### Config

```shell
printf '[server]\nPort = 9000\n' > app.ini
```

::: tip
Nginx UI also starts without `app.ini`. It then listens on port `9000` and creates the file.
:::

### Run

::: code-group

```shell [In Terminal]
./nginx-ui -config app.ini
```

```shell [In Background]
nohup ./nginx-ui -config app.ini -pidfile nginx-ui.pid &
```

:::

### Stop

::: code-group

```shell [In Terminal]
^C   # Ctrl+C
```

```shell [In Background]
kill -TERM "$(cat nginx-ui.pid)"
```

:::

## Getting the Install Secret

The install wizard asks for a one-time secret, so that only somebody with access to the server can finish the setup.
Nginx UI creates it at every start until the setup is complete, and stores it in `.install_secret` next to `app.ini`.

| Installation | Where to find it |
|---|---|
| Linux script | The script prints it at the end. Later: `/usr/local/etc/nginx-ui/.install_secret`, or `$DATA_PATH/.install_secret` if you set `DATA_PATH` |
| Homebrew | `$(brew --prefix)/etc/nginx-ui/.install_secret` |
| Docker | `docker exec <container_name> cat /etc/nginx-ui/.install_secret`, or the directory you mounted to `/etc/nginx-ui` |
| Winget and executable | The directory of the `app.ini` that Nginx UI uses |

Nginx UI also writes the secret to its log, for example `docker logs <container_name>`.

The secret is valid for 10 minutes after the start. After that, the wizard is locked: restart Nginx UI to get a new secret.

## Finish the install wizard

1. Open `http://<your_server_ip>:<port>` in the browser. The port is `9000`, or the one you published for Docker.
2. Enter the **Install Secret** and click **Verify Secret**.
3. Look at the **System Check**. Click **Attempt to fix** next to a red entry. If there is no such button, see
   [Troubleshooting](./troubleshooting#self-check). A yellow entry does not block the setup.
4. Click **Next**.
5. In **New Installation**, enter your email address, a username and a password. The email address is used to register with
   the certificate authority. To move an existing instance to this server, use **Restore from Backup** instead.
6. Click **Install**. The sign-in page opens.

## Two-factor authentication on the first sign-in

The wizard turns on **Require MFA for all users** by default. At the first sign-in, set up an authenticator app and save
the recovery codes somewhere outside Nginx UI.

To skip this, turn the switch off in the wizard or set `NGINX_UI_AUTH_MFA_REQUIRED=false` before the first start. See
[MFA policy and recovery](./mfa#new-installations).

## Next steps

- [Create your first site](./first-site) with a certificate.
- [Put Nginx UI behind HTTPS](./nginx-proxy-example) and restrict who can reach it.
- [Back up](./backup-restore) the configuration.
- [Add users](./users) or [connect more servers](./nodes-and-namespaces).
