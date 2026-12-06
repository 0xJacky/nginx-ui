# Getting Started

## Try It Now

You can try Nginx UI directly by the [demo](https://demo.nginxui.com).

- Username：admin
- Password：admin

## Before Use

The Nginx UI follows the Debian web server configuration file standard. Created site configuration files will be placed
in the `sites-available` folder that under the Nginx configuration folder (auto-detected). The configuration files for
an enabled site will create a soft link to the `sites-enabled` folder. You may need to adjust the way the configuration
files are organised.

For non-Debian (and Ubuntu) systems, you may need to change the contents of the `nginx.conf` configuration file to the
Debian style as shown below.

```nginx
http {
	# ...
	include /etc/nginx/conf.d/*.conf;
	include /etc/nginx/sites-enabled/*;
}
```

For more
information: [debian/conf/nginx.conf](https://salsa.debian.org/nginx-team/nginx/-/blob/debian/latest/debian/conf/nginx.conf#L60-L61)

## Installation

We provide several installation methods to suit different needs:

- **macOS/Linux**: Use [Homebrew](./install-homebrew) for the easiest installation
- **Windows**: Use [Winget](./install-winget) for Windows package management
- **Linux**: Use the [installation script](./install-script-linux) to directly control the host machine's Nginx
- **Docker**: [Install via Docker](#install-with-docker) with our bundled image that includes Nginx
- **Kubernetes**: Use the [official Helm chart](./install-kubernetes) with persistent volumes
- **OpenWrt 25.12+**: Use the [self-hosted signed APK repository](./install-openwrt)
- **Unraid**: Use the [official standalone or SWAG Community Applications template](./install-unraid)
- **Advanced**: Download from [latest release](https://github.com/0xJacky/nginx-ui/releases/latest) and [run executable directly](#run-executable-directly), or [manually build it](./build)

In the first runtime of Nginx UI, please visit `http://<your_server_ip>:<listen_port>`
in your browser to complete the follow-up configurations.

In addition, we provide [an example](./nginx-proxy-example) of using Nginx to reverse proxy Nginx UI,
which can be used after installation is complete.

### Getting the Install Secret

Before the web setup can continue, Nginx UI requires a one-time install secret on first startup.
The secret is stored in a hidden file named `.install_secret` in the same directory as `app.ini`.

You can obtain it in different ways depending on how you installed Nginx UI:

- **Linux installation script**: The script prints the secret after the service starts. If you miss it, read `$DATA_PATH/.install_secret` (default: `/usr/local/etc/nginx-ui/.install_secret`).
- **Homebrew**: Read `.install_secret` from the same directory as `app.ini`, such as `/opt/homebrew/etc/nginx-ui/.install_secret`, `/usr/local/etc/nginx-ui/.install_secret`, or `/home/linuxbrew/.linuxbrew/etc/nginx-ui/.install_secret`.
- **Docker / Docker Compose**: Read `.install_secret` from the host directory mounted to `/etc/nginx-ui`. If you did not mount that directory, run `docker exec <container_name> cat /etc/nginx-ui/.install_secret`.
- **Winget**: Read `.install_secret` from the same directory as `app.ini`, typically `%LOCALAPPDATA%\nginx-ui\.install_secret` or `C:\ProgramData\nginx-ui\.install_secret`.
- **Run executable directly / manual build**: Read `.install_secret` from the same directory as the config file you pass to `-config`.

The secret is only valid during the first-run setup window and will be removed after setup completes or expires.

### Two-factor authentication on the first sign-in

The install wizard turns on **Require MFA for all users** by default. After installation, the first
sign-in asks you to enroll a TOTP authenticator app or a passkey and shows recovery codes. Save them
somewhere outside Nginx UI. To skip this, turn the switch off in the wizard or set
`NGINX_UI_AUTH_MFA_REQUIRED=false`. See [MFA policy and recovery](./mfa#new-installations).

## Install with Homebrew

For macOS and Linux users, you can install Nginx UI using Homebrew, which provides the easiest installation experience.

::: tip

This installation method is available for macOS and Linux. For other operating systems, please use alternative installation methods.

:::

### Install

```bash
brew install 0xjacky/tools/nginx-ui
```

### Start Service

```bash
# Start the service
brew services start nginx-ui

# Or run in foreground
nginx-ui
```

### Stop Service

```bash
brew services stop nginx-ui
```

### Upgrade

```bash
brew upgrade nginx-ui
```

### Uninstall

```bash
# Stop the service first
brew services stop nginx-ui

# Uninstall the package
brew uninstall nginx-ui

# Optionally remove the tap
brew untap 0xjacky/tools
```

::: warning

After uninstalling, configuration files and data will be preserved in:
- **macOS**: `~/Library/Application Support/nginx-ui/`
- **Linux**: `~/.local/share/nginx-ui/` or `~/.config/nginx-ui/`

If you want to completely remove all data, please delete these directories manually.

:::

## Install with Docker

Our docker image [uozi/nginx-ui:latest](https://hub.docker.com/r/uozi/nginx-ui) is based on the latest nginx image and
can be used to replace the Nginx on the host. By publishing the container's port 80 and 443 to the host,
you can easily make the switch.

::: tip

The official Docker image listens on container ports `80` and `443`.
Requests to container port `80` are reverse proxied to the Nginx UI backend at `127.0.0.1:9000`.
Access Nginx UI through the host port that you publish to container port `80`.
When using this container for the first time, ensure that the volume mapped to `/etc/nginx` is empty.
If you want to host static files, you can map directories to container.

:::

::: warning


If you want to manage the Nginx of the host, please choose another installation method.
We recommend using the [installation script](./install-script-linux) if you are using Linux.

:::

### Docker Deploy Example

```bash
docker run -dit \
  --name=nginx-ui \
  --restart=always \
  -e TZ=Asia/Shanghai \
  -v /mnt/user/appdata/nginx:/etc/nginx \
  -v /mnt/user/appdata/nginx-ui:/etc/nginx-ui \
  -v /var/www:/var/www \
  -v /var/run/docker.sock:/var/run/docker.sock \
  -p 8080:80 -p 8443:443 \
  uozi/nginx-ui:latest
```

In this example, port `80` and `443` of the container are mapped to port `8080` and `8443` of the host respectively.
You need to visit `http://<your_server_ip>:8080` to access Nginx UI.

The image bundles the official DNS-01 plugin and installs it on the first start. Installed plugins are kept in
`/etc/nginx-ui/plugins`, so keep `/etc/nginx-ui` on a volume as in the example. See [Upgrading to v3](./upgrade-v3.md).

## Run Executable Directly

It is not recommended to run the Nginx UI executable directly for non-testing purposes.
We recommend configuring it as a daemon or using the [installation script](./install-script-linux) on Linux.

### Config

```shell
echo '[server]\nPort = 9000' > app.ini
```

::: tip

The server can still be started without `app.ini`, it will listen on the default port `9000`.

:::

### Run

::: code-group

```shell [In Terminal]
nginx-ui -config app.ini
```

```shell [In Background]
nohup ./nginx-ui -config app.ini -pidfile nginx-ui.pid &
```

:::


### Stop

::: code-group

```shell [In Terminal]
^C   # Press Ctrl+C
```

```shell [In Background]
kill -TERM "$(cat nginx-ui.pid)"
```

:::
