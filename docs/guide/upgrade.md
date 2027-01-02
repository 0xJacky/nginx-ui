# Upgrade Nginx UI

Upgrade in the web interface or with the tool you installed Nginx UI with. If you come from v2, read [Upgrading to v3](./upgrade-v3) first.

## Before you upgrade

1. Read the release notes. The **Upgrade** page shows them below the version.
2. [Create a backup](./backup-restore#create-a-backup) and save its security token.
3. Also copy the directory that holds `app.ini` and the database while Nginx UI is stopped. You need this copy to [go back to the old version](#roll-back).

   | Installation | Directory |
   | --- | --- |
   | Docker | The volume mounted at `/etc/nginx-ui` |
   | Linux install script | `/usr/local/etc/nginx-ui`, on OpenWrt `/etc/nginx-ui` |
   | Others | The directory of your `app.ini` |

4. In a cluster, plan to upgrade all nodes. You cannot [switch to a node](./nodes-and-namespaces#switch-to-a-node) with a different version.

::: warning
The official Docker image runs Nginx and Nginx UI in one container. Your sites are offline while the container is replaced. With the other methods only Nginx UI restarts, and the sites keep working.
:::

## Choose a method

| Installed with | Upgrade with |
| --- | --- |
| Linux install script | [Web interface](#upgrade-in-the-web-interface) or [script](#linux-install-script) |
| Docker with the Docker socket mounted | [Web interface](#upgrade-in-the-web-interface) or [new image](#docker) |
| Docker without the socket | [New image](#docker) only |
| Kubernetes | [Helm](#other-installations) |
| Homebrew, WinGet, OpenWrt package | [Package manager](#other-installations) |

## Upgrade in the web interface

This needs an administrator account and access to GitHub, directly or through the [GithubProxy](./config-http#githubproxy).

1. Open **System** > **Upgrade**. With another node selected this page is hidden, so switch to **Local** first.
2. Choose the **Channel**.
3. Select **Upgrade**. On the latest version the button reads **Reinstall**, and on the development channel **Install**.
4. Confirm with two-factor authentication if your account uses it.
5. Wait until the page reloads with the new version.

What happens depends on the installation:

- **Program file.** Nginx UI downloads the release, checks its signature and digest, replaces its own program file and restarts. The user that runs Nginx UI must be allowed to write to the directory of the file.
- **Docker with the socket.** Nginx UI pulls the image `uozi/nginx-ui` with the tag of the new version, stops the container, and starts a new one with the same name, volumes, networks and other options. If the new container does not start, the old one is started again.

::: warning Docker without the socket
Without `/var/run/docker.sock` in the container, or with `NGINX_UI_IGNORE_DOCKER_SOCKET=true`, the web interface replaces only the program inside the container. The change is lost when the container is created again. Pull a new image instead.
:::

## Release channels

| Channel | You get |
| --- | --- |
| **Stable** | The latest release. Use this in production |
| **Pre-release** | The latest pre-release, or the stable release if that is newer |
| **Dev** | The latest build of the development branch. It can be unstable |

Nginx UI remembers the channel of your last upgrade, see [UpgradeChannel](./config-node#upgradechannel).

## Upgrade several nodes

1. Upgrade the main node first.
2. Open **Nodes** and select the nodes.
3. Select **Upgrade**, choose the channel and select **Perform**.

The nodes are upgraded one after the other. If one fails, the log shows the reason and the next one is still upgraded. Each node uses the method of its own installation, so the notes on Docker above apply.

## Docker

With Docker Compose:

```shell
docker compose pull nginx-ui
docker compose up -d nginx-ui
```

With `docker run`, pull the image, remove the container and start it again with the same options:

```shell
docker pull uozi/nginx-ui:latest
docker stop nginx-ui
docker rm nginx-ui
docker run -dit --name=nginx-ui ... uozi/nginx-ui:latest
```

Your data stays in the volumes for `/etc/nginx` and `/etc/nginx-ui`. Check that both are mounted before you remove the container.

If you use Compose and upgraded in the web interface before, pull the image before the next `docker compose up`. The web interface pulls the image by version, so your local `latest` can be older.

## Linux install script

Run the installation command again. It replaces the program and keeps your configuration:

```shell
bash -c "$(curl -L https://cloud.nginxui.com/install.sh)" @ install
```

For another channel or a downloaded file, see [Install script](./install-script-linux).

## Other installations

| Installation | Command |
| --- | --- |
| [Homebrew](./install-homebrew) | `brew upgrade nginx-ui`, then `brew services restart nginx-ui` |
| [WinGet](./install-winget) | `winget upgrade nginx-ui` |
| [OpenWrt](./install-openwrt) | `apk update`, then `apk upgrade nginx-ui` |
| [Kubernetes](./install-kubernetes) | `helm repo update nginx-ui`, then `helm upgrade nginx-ui nginx-ui/nginx-ui --namespace nginx-ui --reuse-values` |

## Old messages of plugins

Error messages that plugins returned before this change can hold a secret from their configuration. The first start after the upgrade removes the text of plugins from the stored messages: the last errors of backups, certificates, DDNS, blocklists, service discovery, ingresses and plugins, the issuance logs, the deployment history and the notifications. The status and the time stay, and so do the messages of Nginx UI itself, except for what follows the text of a plugin in the same message. If you restore a backup from an older version, the next start does the same with its messages.

Where Nginx UI cannot tell who wrote a message, for example a notification that a plugin sent itself or an alert of a site that was renamed, removed or no longer uses the plugin, it only looks for the secrets that are configured now and look like a key. An old secret can stay there. If it cannot cut a secret out, it removes the whole message. All failure reasons in old alerts of a site that a plugin checks now are removed, also those of the built-in check.

Nginx UI cannot clean these copies:

- The log files on disk
- Notifications that were already sent to other services
- Existing backups
- Chats with the assistant

If you find a secret in one of them, replace it at the service it belongs to, then enter the new one in Nginx UI.

## Backups of service tokens

A backup made with a service token now leaves out the credentials of the installation, such as the node secret and the `Secret` in `[crypto]`. Restoring it keeps the current values. See [Backups made with a service token](./config-backup#backups-made-with-a-service-token).

- If your automation backs up with a token, keep a copy of the `[crypto]` section in a safe place. Without it, stored credentials cannot be taken to a new server.
- Backup tasks that exist before the upgrade stay as they are. If a service token created one, edit the task and turn on **Omit Credentials**.
- Existing backups are not changed and still contain the credentials. Keep restricting access to them.
- In a cluster, upgrade all nodes, the one that receives the requests first. A service token cannot create or change backup tasks on an older node.

## Data file permissions and service token configuration access

Nginx UI now keeps its own data files private to the user that runs the service and separates them from service token configuration operations.

- On Linux and macOS, new databases (`database.db`, `inspect.db` and their WAL/SHM/journal side files), local backups, key files, and `app.ini` are created readable only by the owner (`0600`), and existing files are tightened at startup. If a file cannot be changed (for example, on a read-only mount or owned by another user), Nginx UI logs a warning and continues starting.
- Service tokens (`api:read`, `api:write`, `mcp:read`, `mcp:write`) can no longer read Nginx UI data files or copies of them placed in the Nginx configuration directory (including through the Nginx log viewing endpoints), and cannot save or activate configurations whose `root` or `alias` directives can serve the Nginx UI data directory (variable paths with a fixed directory prefix outside the data directory using built-in host/server variables such as `$host` remain allowed). Interactive administrators are not affected.
- In a cluster, upgrade all nodes before using a service token to save or activate Nginx configuration or follow remote Nginx log streams on remote nodes.

## Roll back

A new version may change the database, and there is no way to convert it back. So return to the old version together with the copy of the data you made before the upgrade.

1. Stop Nginx UI.
2. Replace the directory of `app.ini` with your copy. Changes made in Nginx UI after the upgrade are lost.
3. Install the old version:
   - **Docker**: set the image to the old version, for example `uozi/nginx-ui:v3.4.0`, and create the container again.
   - **Linux install script**: download the archive of the old version for your architecture from [GitHub releases](https://github.com/0xJacky/nginx-ui/releases) and run

     ```shell
     bash -c "$(curl -L https://cloud.nginxui.com/install.sh)" @ install --local ./nginx-ui-linux-64.tar.gz
     ```

4. Start Nginx UI and check the version on **System** > **About**.

::: warning
Versions before user roles existed treat every user as an administrator. Disable [read-only users](./user-roles#things-to-know) before you go back to one of them.
:::

## Troubleshooting

| Message | What to do |
| --- | --- |
| update already in progress | Wait until the running upgrade ends |
| permission denied | The user that runs Nginx UI cannot write to the program directory. Upgrade with the install script or your package manager |
| release signature is missing or invalid | The download was incomplete or changed on the way. Check the GithubProxy, then try again |
| upgrader core platform is unsupported | There is no build for this system. Use another installation method |
| Could not verify the upgrade | The new version did not answer within 5 minutes. Check the service or container and its log |
| failed to pull image | The Docker host cannot reach the registry. Pull the image by hand |

## Related

- [Upgrading to v3](./upgrade-v3)
- [Back up and restore](./backup-restore)
- [Nodes and namespaces](./nodes-and-namespaces)
