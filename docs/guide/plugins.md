# Plugins

Plugins add features to Nginx UI, such as the DNS providers for DNS-01 certificates, backup storage or notification channels. This page shows how to install and manage them. To write one, see the [plugin guide](/plugin/overview).

Plugins need Nginx UI v3.0.0 or later and an administrator account.

## Allow marketplace requests

The marketplace is an online catalog. A new installation contacts it only after an administrator agrees, and asks the first administrator who signs in.

- **Allow**: you can browse the marketplace, and Nginx UI checks for plugin updates once a day.
- **Don't allow**: nothing is sent. You can still install plugins [from a file](#install-from-a-file) or [offline](#install-on-a-server-without-internet-access).

To change the answer later, open **Preference** > **Plugins** and use **Review and decide** or the **Enable Marketplace** switch. Each node of a cluster has its own answer. For the addresses contacted and the data sent, see [Marketplace requests](./config-plugin#marketplace-requests).

## Install from the marketplace

1. Open **System** > **Plugins** and select the **Marketplace** tab.
2. Find the plugin and select **Install**.
3. Check the publisher, the version and the **Requested permissions**.
4. Leave **Enable after install** on to start it right away, then confirm.

Plugins that it depends on are installed with it.

## Install from a file

Use this for a package you got from its author or downloaded on another machine.

1. Open **System** > **Plugins** and select **Install from file**.
2. Select the `.tar.gz` package. Nginx UI shows its name, trust level, platforms and permissions before it installs anything.
3. If you have nodes, choose under **Also install to child nodes** where else to install it.
4. Select **Install**.

On the command line, use `nginx-ui plugin install <package>`.

## Install on a server without internet access

1. On a machine with internet access and Nginx UI, download the package for the platform of the server:

   ```shell
   nginx-ui plugin fetch com.nginxui.dns01 --platform linux-amd64
   ```

2. Copy the `.tar.gz` file into the `plugins/packages` directory next to `app.ini` on the server.
3. Restart Nginx UI. It installs packages that are new or newer than the installed version.
4. Open **System** > **Plugins** and turn a new plugin on.

The last step is not needed for the DNS-01 plugin when the server has DNS-01 certificates.

## Trust levels

Each package carries a signature that tells who published it:

| Level | Publisher | Can be installed |
| --- | --- | --- |
| **Official** | The Nginx UI project | Yes |
| **Verified** | A partner of the project | Yes |
| **Community** | A third party, not reviewed | While **Allow Community Plugins** is on |
| **Unsigned** | Unknown | Only in **Developer Mode**, which is meant for plugin development |

::: warning
A plugin is a program that runs on your server. Install community plugins only if you trust the author, and leave **Developer Mode** off in production.
:::

## Permissions

A plugin lists what it wants to access, for example the network, access logs or stored DNS credentials. Installing it approves the list you see in the dialog. A version that asks for more than you approved stays off until you approve it, and shows the status **Needs approval**:

1. Turn on its switch.
2. Read the list in **Approve permissions**. New permissions are marked.
3. Select **Approve and enable**, or cancel to leave it off.

## Configure a plugin

Select a plugin on the **Installed** tab:

- **Overview** shows its permissions, update channel and cluster sync.
- **Settings** holds its options.
- **Logs** shows its output. Look here first when the status is **Error**. Only administrators see this tab, because a plugin may write passwords or tokens to its log.

A plugin with the status **Standby** is fine. It starts when it is needed.

## Update plugins

1. On the **Installed** tab, select **Update** on a plugin with a newer version. **Release notes** shows the changes.
2. Check the permissions in the dialog and confirm. Settings and data are kept.

To update without asking, turn on **Automatic Updates** in **Preference** > **Plugins**. It covers **Official** and **Verified** plugins, as long as the permissions they ask for do not grow.

**Update channel** in the plugin's **Overview** decides which releases you get: **Stable**, **Beta** or **Development**.

To install an older version, open the plugin on the **Marketplace** tab, find the version under **Versions** and install it. Data written by the newer version may not work with it.

## Disable or uninstall a plugin

- To disable a plugin, turn off its switch. Settings and data stay. If certificates renew through it, Nginx UI lists them first, and they are not renewed until you turn it on again.
- To remove it, open the menu on its card and select **Uninstall**.

::: warning
Uninstalling deletes the files, data and settings of the plugin on this node. Other nodes are not touched.
:::

## Sync plugins to nodes

To send a plugin once, open the menu on its card, select **Sync to nodes**, choose the nodes and confirm.

To keep nodes aligned:

1. On the plugin's card, select **Nodes: Manual**.
2. Turn on **Automatic installation**.
3. Select the nodes, or none for all nodes, including those you add later.
4. Turn on **Also sync the plugin settings** if the nodes should use the same settings. This also sends secrets in the settings to the nodes.
5. Save.

The nodes then get the same version, enabled state and update channel. Nginx UI checks this every 10 minutes. Uninstalling a plugin here does not remove it from the nodes.

The **Nodes** tab compares every node with this server:

| State | Meaning |
| --- | --- |
| **In sync** | Same version and state |
| **Outdated** | Another version, or enabled on one side only |
| **Not installed** | The plugin is missing on the node |
| **Unsupported platform** | There is no package for the system of the node |
| **Unsupported** | The Nginx UI version of the node cannot run this plugin |
| **Opted out** | **Accept plugin sync** is off for the [node](./nodes-and-namespaces#add-a-node) |
| **Offline**, **Error** | The node did not answer, or answered with an error |

## The official DNS-01 plugin

`com.nginxui.dns01` provides the DNS providers for [DNS-01 certificates](./certificates). The official Docker image includes it. Elsewhere, Nginx UI installs it on its own when a certificate needs it and marketplace requests are allowed. See [DNS-01 plugin](./config-plugin#dns-01-plugin).

## Troubleshooting

| Problem | What to do |
| --- | --- |
| **The marketplace waits for your permission** | Select **Review and decide** |
| **The marketplace is unavailable** | Check the internet access of the server and the [GithubProxy](./config-http#githubproxy) setting, then select **Retry** |
| This package has no build for this node | Download the package for the platform shown in the message |
| **Install the plugins below first** | Install the listed plugins, then try again |
| Status **Incompatible** | The plugin and this version of Nginx UI do not fit together. Update the plugin or Nginx UI |
| Status **Missing** | The files are gone, for example after a restore on a new server. Install the plugin again |
| Plugin is in use by … | Another plugin depends on this one. Uninstall that plugin first |
| The publisher withdrew this version | Update the plugin, or disable it until a new version is available |

## Related

- [Plugin configuration](./config-plugin)
- [Signing and trust](/plugin/signing)
- [Nodes and namespaces](./nodes-and-namespaces)
- [DNS](./dns)
