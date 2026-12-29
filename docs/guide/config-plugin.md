# Plugin

- Version: `>= v3.0.0`

Plugins add capabilities to Nginx UI, such as the DNS providers for DNS-01 certificates. They are managed on **System > Plugins**, and the options of this section are shown in **Preference > Plugins**. To install and manage plugins step by step, see [Plugins](./plugins). Writing a plugin is covered in the [plugin guide](/plugin/overview).

## Installing Plugins

A plugin can be installed:

- from the marketplace, on the **Marketplace** tab of the Plugins page;
- from a package file (`.tar.gz`) with **Install from file**, or with `nginx-ui plugin install <package>`;
- offline, by copying the package into the `packages` directory inside the plugin directory (by default `<config dir>/plugins/packages`). Nginx UI installs it the next time it starts, when it is newer than the installed version, and then moves it to `packages/installed`.

To get a package for a node without internet access, run `nginx-ui plugin fetch <plugin id> --platform <os>-<arch>` on a machine that can reach the marketplace, for example `--platform linux-amd64`. `--platform all` downloads the packages of every platform.

Every package is signed. Its signer decides its trust level:

| Level | Signer | Installs |
| --- | --- | --- |
| `official` | the Nginx UI project | normally |
| `verified` | a partner the project vouches for | normally |
| `community` | the plugin author | when [AllowCommunityPlugins](#allowcommunityplugins) is on, after a confirmation |
| `unsigned` | nobody, or an unknown key | only in [DeveloperMode](#developermode) |

The install dialog lists the permissions a plugin asks for, and installing it approves them. A later version that asks for more stays disabled until you approve it. See [Signing and Trust](/plugin/signing) for the details.

## Marketplace Requests

The marketplace is an online catalog, so using it means Nginx UI sends requests to the internet, some of them in the background. A new installation sends none of them until an administrator has read what they are and allowed them.

### What is contacted

- The plugin catalogs: the official catalog `https://plugins.nginxui.com/v1/index.json` and every catalog in [MarketplaceSources](#marketplacesources). Next to the official catalog, Nginx UI also reads `partners.json` and its signature, the list of partner signing keys.
- The addresses a catalog lists for the description (readme) and the packages of a plugin. For the official catalog they are on GitHub. Nginx UI fetches files on GitHub through the [GithubProxy](./config-http.md#githubproxy), which is `https://cloud.nginxui.com/` when the option is empty, and directly from GitHub when the proxy refuses the request.
- While the marketplace is open, your browser loads plugin icons and screenshots directly from the catalog hosts, `plugin-media.nginxui.com`, the hosts of the plugin packages and GitHub. The description and the release notes of a plugin can also show images from any host its author chose. These loads come from your browser, so they show its IP address and, as the referrer, the address of this Nginx UI.

### When

- About 5 minutes after Nginx UI starts and then once a day, to refresh the catalog, check the installed plugins for updates and, with [AutoUpdate](#autoupdate) on, install them.
- When Nginx UI starts and once a day, to refresh the partner key list, to install the [DNS-01 plugin](#dns-01-plugin) when a certificate uses DNS-01 and the plugin is missing, and to update an `official` plugin that no longer runs after an Nginx UI upgrade.
- When you open the Plugins page or its Marketplace tab, view a plugin, install or update one, test a catalog address, or sync plugins to cluster nodes.
- With the sync policy `auto` for a plugin, whenever a node is behind, which is checked every 10 minutes: the node installs the plugin from the marketplace, and when that fails the controller reads the catalog and may download the package for the platform of the node.

### What the requests carry

They are plain downloads of files: GET requests over HTTPS. Plain HTTP is only used for a catalog or [GithubProxy](./config-http.md#githubproxy) address you set with `http://`, or for downloads with [AllowInsecureDownloadURL](#allowinsecuredownloadurl) on. Nginx UI adds no instance ID, no account and no list of your installed plugins. Like any request, they show the server your public IP address, and the download of a package shows which plugin and version was requested.

### Your choice

On a new installation, the first administrator who signs in is asked once. Until then nothing is sent, also not by the background jobs.

- **Allow**: the marketplace works as described above.
- **Don't allow**: this turns [MarketplaceEnabled](#marketplaceenabled) off. Nginx UI sends none of the requests above, and the API endpoints that read the catalog answer with the error `plugin marketplace is disabled`. Plugins still install from a package file and from the offline `packages` directory. Certificates that use DNS-01 need the DNS-01 plugin: the official Docker image includes it, other installations then install it from a file.

The answer is stored in [MarketplaceConsent](#marketplaceconsent). You can change it at any time in **Preference > Plugins**. While the requests are allowed, turning the **Enable Marketplace** switch off stops them right away. While they are not, the switch is read-only: **Review and decide** in the **Marketplace Requests** row below it shows this description, and allowing the requests there turns the switch on. Saving the settings never changes the switch or the answer, whatever it sends, so a page that was loaded before another administrator answered cannot undo that answer. Only an administrator signed in to the web UI can answer. A service token cannot, and it cannot change the switch either.

An installation that was already running before Nginx UI started asking keeps working as before, so nothing it relies on stops. It shows this description once as a notice that can be dismissed.

An installation whose marketplace is turned off stays off and is not asked. Earlier versions still read the catalog with the marketplace off when someone opened the Marketplace tab, viewed a plugin, checked for updates or tested a catalog address; now the switch stops these requests too, and the Marketplace tab says that it is turned off. A controller with the marketplace off cannot check the catalog for a withdrawn version before it pushes a plugin to a node.

For an unattended deployment, set `NGINX_UI_PLUGIN_MARKETPLACE_ENABLED=true` to allow the requests without the prompt, or `NGINX_UI_PLUGIN_MARKETPLACE_ENABLED=false` to turn the marketplace off. The variable answers as long as no administrator has answered, also after it was `false` before. It does not overrule an administrator who did not allow the requests in the web UI: the marketplace then stays off until an administrator allows the requests in **Preference > Plugins**. Only the environment variable counts as an answer. A `MarketplaceEnabled = true` line in `app.ini` does not, because Nginx UI writes that default into the file itself.

In a cluster every node has its own answer, because every node sends its own requests. A node nobody has answered for yet shows the question on the Marketplace tab of its Plugins page when you select it. Syncing a plugin to such a node still works when the controller has a package for the platform of the node: it pushes that package instead of letting the node download it.

The commands `nginx-ui plugin fetch` and `nginx-ui plugin marketplace list` contact the catalog whenever you run them, whatever the answer is: running the command is the request.

## DNS-01 Plugin

The DNS providers used by DNS-01 certificates are not part of Nginx UI itself since v3.0.0. They are provided by the official plugin `com.nginxui.dns01`, which takes about 60 MB once installed.

When a certificate uses the DNS-01 challenge and the plugin is missing, Nginx UI installs it on its own, at startup and once a day. It takes the package from the offline `packages` directory first, then from [BundledDir](#bundleddir), then from the marketplace, and only accepts an `official` package. The official Docker image bundles the plugin and installs and enables it on the first start of a container.

The marketplace is only used when its [requests are allowed](#marketplace-requests). On a new installation where nobody has answered yet, or where the marketplace is off, the plugin is not downloaded: the certificate pages show that the DNS-01 plugin is missing, and installing it from there asks for the answer first.

After you uninstall the plugin it is not installed again, unless a certificate still needs DNS-01.

### Recursive DNS servers

The plugin has a setting of its own, **Recursive DNS servers**, in the Settings tab of the plugin under System → Plugins. It replaces the deprecated [RecursiveNameservers](./config-cert.md#recursivenameservers) option, whose value is copied into it when the plugin is first installed.

The plugin uses these servers for two things:

- to find the DNS zone of a domain before it creates the validation record (since plugin 1.0.2);
- to check that the record is visible, when a certificate turns on the public resolver check.

When the setting is empty, the plugin asks the resolvers of the operating system. The zone is the first name, going up from `_acme-challenge.<domain>`, for which the resolver returns an SOA record. If your network has an internal (split-horizon) DNS zone such as `sub.example.com`, the system resolver answers for that zone, and the DNS provider is then asked for a zone it does not have. The request fails with an error such as "zone could not be found" or "This service does not exist".

In that case set public resolvers, for example `1.1.1.1:53` and `8.8.8.8:53`, so that the zone lookup finds the zone your DNS provider hosts.

## Enabled

- Type: `boolean`
- Default: `true`

The switch of the whole plugin system. Turning it off stops every plugin and hides the plugin pages.

## Dir

- Type: `string`
- Default: `plugins` in the directory that holds `app.ini`

The directory of the installed plugins and of the `packages` directory for offline installs. In the official Docker image this is `/etc/nginx-ui/plugins`, inside the `/etc/nginx-ui` volume. This option can only be set in `app.ini` or with its environment variable.

## BundledDir

- Type: `string`
- Default: empty

A read-only directory of plugin packages that a distribution ships next to the binary. Each bundled plugin is installed and enabled once per node and upgraded when the bundled package is newer. A bundled plugin you uninstalled does not come back. Only `official` packages are installed from this directory. The official Docker image sets it to `/usr/local/share/nginx-ui/plugins`. This option can only be set in `app.ini` or with its environment variable.

## DefaultSyncPolicy

- Type: `string`
- Default: `manual`
- Values: `manual`, `auto`

The cluster sync policy given to newly installed plugins. `auto` keeps the plugin installed on the child nodes, with the same version and enabled state.

Disabled nodes are skipped, by the automatic sync and by **Sync to nodes** alike. When every node selected for a plugin is disabled, it is synced to no node, and not to all of them. With `auto`, a node catches up within 10 minutes after you enable it. With `manual`, sync the plugin again.

## MarketplaceEnabled

- Type: `boolean`
- Default: `true`

Turns the marketplace on. Without it, Nginx UI sends no [marketplace request](#marketplace-requests), and plugins install from files and from the offline directory only.

The marketplace also needs an answer that allows its requests, see [MarketplaceConsent](#marketplaceconsent). In **Preference > Plugins** the switch follows that answer: allowing the requests turns it on, declining them turns it off, and saving the settings leaves it as it is. `app.ini` and the environment variable still set it.

## MarketplaceConsent

- Type: `string`
- Default: empty
- Values: `pending`, `accepted`, `declined`, `implied`, `acknowledged`

The answer to the [marketplace requests](#marketplace-requests) question. Nginx UI stores it here and you normally do not set it yourself:

| Value | Meaning | Requests are sent |
| --- | --- | --- |
| `pending` | Nobody has answered yet: a new installation, or one whose marketplace was off. | No |
| `accepted` | An administrator allowed the requests, or `NGINX_UI_PLUGIN_MARKETPLACE_ENABLED=true` was set while nobody had answered. | Yes |
| `declined` | An administrator did not allow them, in the prompt or by turning the switch off. | No |
| `implied` | The installation was already running before Nginx UI started asking. The notice has not been dismissed yet. | Yes |
| `acknowledged` | Like `implied`, after the notice was dismissed. | Yes |

Requests are only sent while [MarketplaceEnabled](#marketplaceenabled) is on as well. When the key is missing, Nginx UI decides the value on its next start: `pending` when the marketplace is off or the installation is new, `implied` for an installation that has been used, and `accepted` for a new one with `NGINX_UI_PLUGIN_MARKETPLACE_ENABLED=true`. The public demo gets `acknowledged`. Any other value counts as `pending`.

This option can only be set in `app.ini` or with its environment variable. The environment variable overrides `app.ini` on every start, including an answer an administrator gave in the web UI. Restoring a backup keeps the value this node has stored, also when the backup is restored in full, so a restore does not allow the requests for a node that has not allowed them. A node that has not answered yet still waits for an answer, and one that declined is asked again when the backup turns [MarketplaceEnabled](#marketplaceenabled) on. Only when this node has no stored value does a full restore take the one of the backup.

## MarketplaceSources

- Type: `[]string`
- Default: empty

URLs of additional plugin catalogs, in the order they are merged. The official catalog `https://plugins.nginxui.com/v1/index.json` is always read, in front of the others. Sources are managed on the Marketplace tab of the Plugins page.

## TrustedPublicKeys

- Type: `[]string`
- Default: empty

Minisign public keys of trusted publishers, each optionally followed by a space and the publisher name. Packages signed with these keys install as `community` plugins, also when they are uploaded or copied into the offline directory. Shown as **Trusted Publishers** in **Preference > Plugins**.

## AllowCommunityPlugins

- Type: `boolean`
- Default: `true`

Allows installing `community` plugins. Each install asks for a confirmation.

## AllowUploads

- Type: `boolean`
- Default: `true`

Allows installing packages uploaded from the browser or with the command line.

## AutoUpdate

- Type: `boolean`
- Default: `false`

Updates `official` and `verified` plugins on their own, as long as the permissions they ask for stay the same.

## AllowInsecureDownloadURL

- Type: `boolean`
- Default: `false`

Accepts plain `http` catalog and download addresses. Only use it for a private catalog on a trusted network.

## DeveloperMode

- Type: `boolean`
- Default: `false`

Allows installing unsigned plugins from every source. Only turn it on while developing a plugin, never on a production node.

## MemoryLimitMB

- Type: `int`
- Default: `0` (unlimited)

The memory limit of every plugin process, in MiB. A plugin that asks for a smaller limit gets its own. Applies on Linux with cgroup v2 only.

## CPUPercent

- Type: `int`
- Default: `0` (unlimited)

The CPU limit of every plugin process, in percent of one core: `100` is one core. A plugin that asks for a smaller limit gets its own. Applies on Linux with cgroup v2 only.

## CgroupRoot

- Type: `string`
- Default: `/sys/fs/cgroup`

The cgroup v2 mount point the limits are enforced under. Each plugin gets `<CgroupRoot>/nginx-ui/plugins/<id>`. This option can only be set in `app.ini` or with its environment variable.
