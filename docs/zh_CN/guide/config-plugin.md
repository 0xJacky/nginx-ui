# Plugin

- 版本：`>= v3.0.0`

插件为 Nginx UI 增加能力，例如 DNS-01 证书所需的 DNS 服务商。插件在 **系统 > 插件** 中管理，本节的选项显示在 **偏好设置 > 插件** 中。安装和管理插件的步骤，请参阅[插件](./plugins)。如何编写插件，请参阅[插件开发指南](/zh_CN/plugin/overview)。

<span id="installing-plugins"></span>

## 安装插件

插件可以通过以下方式安装：

- 从插件页面的 **市场** 标签页安装；
- 通过 **从文件安装** 上传安装包（`.tar.gz`），或执行 `nginx-ui plugin install <安装包>`；
- 离线安装：把安装包复制到插件目录下的 `packages` 目录（默认为 `<配置目录>/plugins/packages`）。Nginx UI 下次启动时，如果安装包的版本比已安装的版本新，就会安装它，然后把安装包移到 `packages/installed`。

要为无法访问外网的节点准备安装包，可以在能访问插件市场的机器上执行 `nginx-ui plugin fetch <插件 ID> --platform <os>-<arch>`，例如 `--platform linux-amd64`。使用 `--platform all` 会下载所有平台的安装包。

每个安装包都带有签名，签名者决定了它的信任级别：

| 级别 | 签名者 | 安装条件 |
| --- | --- | --- |
| `official` | Nginx UI 项目 | 直接安装 |
| `verified` | 项目认可的合作伙伴 | 直接安装 |
| `community` | 插件作者 | 开启 [AllowCommunityPlugins](#allowcommunityplugins) 时，确认后安装 |
| `unsigned` | 无签名或未知密钥 | 仅在 [DeveloperMode](#developermode) 下可以安装 |

安装对话框会列出插件申请的权限，安装即表示批准。之后的版本如果申请更多权限，会保持停用，直到您批准。详见 [签名与信任](/zh_CN/plugin/signing)。

<span id="marketplace-requests"></span>

## 插件市场请求

插件市场是一个在线目录，使用它意味着 Nginx UI 会向互联网发送请求，其中一部分在后台进行。新安装的实例在管理员阅读说明并允许之前，不会发送其中任何请求。

### 访问哪些地址

- 插件目录：官方目录 `https://plugins.nginxui.com/v1/index.json`，以及 [MarketplaceSources](#marketplacesources) 中的每个目录。Nginx UI 还会读取官方目录旁的 `partners.json` 及其签名，即合作伙伴签名密钥列表。
- 目录中列出的插件说明（readme）和安装包地址。官方目录的这些文件托管在 GitHub 上。Nginx UI 通过 [GithubProxy](./config-http.md#githubproxy) 获取 GitHub 上的文件，该选项为空时使用 `https://cloud.nginxui.com/`；代理拒绝请求时改为直接访问 GitHub。
- 打开插件市场时，您的浏览器会直接从目录所在的主机、`plugin-media.nginxui.com`、插件安装包所在的主机和 GitHub 加载插件图标和截图。插件的说明和发行说明还可能显示来自作者所选任意主机的图片。这些加载由您的浏览器发起，因此对方能看到浏览器的 IP 地址，并通过 Referer 看到此 Nginx UI 的地址。

### 何时发送

- Nginx UI 启动约 5 分钟后，以及此后每天一次：刷新目录、检查已安装插件的更新；开启 [AutoUpdate](#autoupdate) 时还会安装这些更新。
- Nginx UI 启动时以及每天一次：刷新合作伙伴密钥列表；有证书使用 DNS-01 而 [DNS-01 插件](#dns-01-插件) 缺失时安装该插件；更新在 Nginx UI 升级后无法运行的 `official` 插件。
- 当您打开插件页面或其中的市场标签页、查看插件、安装或更新插件、测试目录地址，或把插件同步到集群节点时。
- 插件的同步策略为 `auto` 时，每当有节点落后（每 10 分钟检查一次）：节点会从插件市场安装该插件；安装失败时，主控节点会读取目录，并可能下载适用于该节点平台的安装包。

### 请求携带什么

这些请求只是普通的文件下载：通过 HTTPS 发送的 GET 请求。只有当您用 `http://` 设置了目录或 [GithubProxy](./config-http.md#githubproxy) 地址，或开启了 [AllowInsecureDownloadURL](#allowinsecuredownloadurl) 后下载时，才会使用明文 HTTP。Nginx UI 不会附加实例 ID、账号或已安装插件的列表。与任何请求一样，服务器能看到您的公网 IP 地址；下载安装包时，服务器还能看到请求的是哪个插件的哪个版本。

### 您的选择

在新安装的实例上，第一位登录的管理员会被询问一次。在此之前不会发送任何请求，后台任务也不会。

- **允许**：插件市场按上面的说明工作。
- **不允许**：这会关闭 [MarketplaceEnabled](#marketplaceenabled)。Nginx UI 不再发送上述任何请求，读取目录的 API 接口会返回错误 `plugin marketplace is disabled`。仍然可以通过安装包文件和离线 `packages` 目录安装插件。使用 DNS-01 的证书需要 DNS-01 插件：官方 Docker 镜像已内置该插件，其他安装方式需要通过文件安装。

答复保存在 [MarketplaceConsent](#marketplaceconsent) 中。您可以随时在 **偏好设置 > 插件** 中更改。允许请求时，关闭 **启用市场** 开关会立即停止这些请求。不允许请求时，该开关为只读：开关下方 **市场请求** 一行中的 **查看并决定** 会显示这份说明，在其中允许请求后开关随之打开。保存设置永远不会更改该开关或答复，无论请求中发送了什么，因此在其他管理员答复之前加载的页面无法撤销该答复。只有登录 Web 界面的管理员可以答复。服务令牌不能答复，也不能更改该开关。

在 Nginx UI 开始询问之前就已在运行的实例会保持原有行为，它所依赖的功能不会中断。这类实例会把这份说明显示一次，作为一条可以关闭的提示。

插件市场已关闭的实例保持关闭，也不会被询问。在更早的版本中，即使插件市场已关闭，打开市场标签页、查看插件、检查更新或测试目录地址时仍会读取目录；现在该开关也会阻止这些请求，市场标签页会提示市场已关闭。插件市场已关闭的主控节点在向节点推送插件前，无法通过目录检查该版本是否已被撤回。

对于无人值守的部署，可以设置 `NGINX_UI_PLUGIN_MARKETPLACE_ENABLED=true`，无需询问即允许这些请求；或设置 `NGINX_UI_PLUGIN_MARKETPLACE_ENABLED=false` 关闭插件市场。只要还没有管理员答复，该变量就算作答复，即使它此前为 `false`。管理员已在 Web 界面中选择不允许时，它不会推翻这一选择：插件市场会保持关闭，直到管理员在 **偏好设置 > 插件** 中允许这些请求。只有环境变量算作答复。`app.ini` 中的 `MarketplaceEnabled = true` 不算，因为这个默认值是 Nginx UI 自己写入文件的。

在集群中，每个节点都有自己的答复，因为每个节点各自发送请求。尚未答复的节点，在您选中它后，会在其插件页面的市场标签页显示这个问题。只要主控节点拥有适用于该节点平台的安装包，向这类节点同步插件仍然可用：主控节点会直接推送安装包，而不是让节点自行下载。

`nginx-ui plugin fetch` 和 `nginx-ui plugin marketplace list` 命令在每次运行时都会访问目录，与答复无关：运行命令本身就是发起请求。

<span id="dns-01-plugin"></span>

## DNS-01 插件

从 v3.0.0 起，DNS-01 证书使用的 DNS 服务商不再内置在 Nginx UI 中，而是由官方插件 `com.nginxui.dns01` 提供，安装后约占用 60 MB。

当有证书使用 DNS-01 验证而该插件尚未安装时，Nginx UI 会在启动时以及每天自动安装它。安装包依次从离线 `packages` 目录、[BundledDir](#bundleddir) 和插件市场获取，并且只接受 `official` 级别的安装包。官方 Docker 镜像内置了该插件，容器首次启动时会自动安装并启用。

只有在[允许插件市场请求](#插件市场请求)时才会使用插件市场。在尚无人答复的新安装实例上，或插件市场已关闭时，不会下载该插件：证书页面会提示 DNS-01 插件缺失，从那里安装时会先询问是否允许。

卸载该插件后，除非仍有证书需要 DNS-01，否则不会被重新安装。

<span id="recursive-dns-servers"></span>

### 递归 DNS 服务器

该插件有自己的设置项 **递归 DNS 服务器**，位于 系统 → 插件 中该插件的“设置”标签页。它取代了已弃用的 [RecursiveNameservers](./config-cert.md#recursivenameservers) 选项，插件首次安装时会把该选项的值复制过来。

插件在两处使用这些服务器：

- 创建验证记录之前，查找域名所在的 DNS 区域（自插件 1.0.2 起）；
- 证书开启“检查公共解析服务器”时，检查记录是否可见。

留空时，插件使用操作系统的解析服务器。区域的判定方式是：从 `_acme-challenge.<域名>` 逐级向上查询，第一个由解析服务器返回 SOA 记录的名称即为区域。如果内网存在内部（分离解析）DNS 区域，例如 `sub.example.com`，系统解析服务器会对该区域作出应答，插件随后就会向 DNS 服务商请求一个它并不托管的区域，并报出类似 “zone could not be found” 或 “This service does not exist” 的错误。

遇到这种情况，请填写公共解析服务器，例如 `1.1.1.1:53` 和 `8.8.8.8:53`，这样区域查找得到的就是 DNS 服务商托管的区域。

## Enabled

- 类型：`boolean`
- 默认值：`true`

整个插件系统的开关。关闭后会停止所有插件，并隐藏插件相关页面。

## Dir

- 类型：`string`
- 默认值：`app.ini` 所在目录下的 `plugins`

已安装插件以及离线安装用的 `packages` 目录所在的目录。在官方 Docker 镜像中为 `/etc/nginx-ui/plugins`，位于 `/etc/nginx-ui` 卷内。此选项只能在 `app.ini` 中或通过环境变量设置。

## BundledDir

- 类型：`string`
- 默认值：空

发行版随程序附带的只读插件安装包目录。每个节点会安装并启用其中的插件一次，并在附带的安装包更新时升级。被卸载的附带插件不会再次出现。此目录只会安装 `official` 级别的安装包。官方 Docker 镜像将其设置为 `/usr/local/share/nginx-ui/plugins`。此选项只能在 `app.ini` 中或通过环境变量设置。

## DefaultSyncPolicy

- 类型：`string`
- 默认值：`manual`
- 可选值：`manual`、`auto`

新安装插件的集群同步策略。`auto` 会让子节点保持安装该插件，并保持版本和启用状态一致。

自动同步和手动 **同步到节点** 都会跳过已禁用的节点。如果为插件选择的节点全部已禁用，则不会同步到任何节点，也不会改为同步到所有节点。使用 `auto` 时，节点启用后会在 10 分钟内补齐；使用 `manual` 时，请重新同步该插件。

## MarketplaceEnabled

- 类型：`boolean`
- 默认值：`true`

开启插件市场。关闭后 Nginx UI 不发送任何[插件市场请求](#插件市场请求)，只能通过文件和离线目录安装插件。

插件市场还需要一个允许其请求的答复，见 [MarketplaceConsent](#marketplaceconsent)。在 **偏好设置 > 插件** 中，此开关跟随该答复：允许请求会打开它，不允许会关闭它，保存设置不会改变它。`app.ini` 和环境变量仍然可以设置它。

## MarketplaceConsent

- 类型：`string`
- 默认值：空
- 可选值：`pending`、`accepted`、`declined`、`implied`、`acknowledged`

对[插件市场请求](#插件市场请求)这一问题的答复。它由 Nginx UI 保存，通常不需要自己设置：

| 值 | 含义 | 是否发送请求 |
| --- | --- | --- |
| `pending` | 尚无人答复：新安装的实例，或插件市场原本就已关闭的实例。 | 否 |
| `accepted` | 管理员已允许，或在无人答复时设置了 `NGINX_UI_PLUGIN_MARKETPLACE_ENABLED=true`。 | 是 |
| `declined` | 管理员不允许：在询问时选择不允许，或关闭了开关。 | 否 |
| `implied` | 实例在 Nginx UI 开始询问之前就已在运行，提示尚未关闭。 | 是 |
| `acknowledged` | 与 `implied` 相同，提示已关闭。 | 是 |

只有同时开启 [MarketplaceEnabled](#marketplaceenabled) 时才会发送请求。缺少此项时，Nginx UI 会在下次启动时确定它的值：插件市场已关闭或实例为新安装时为 `pending`，已使用过的实例为 `implied`，设置了 `NGINX_UI_PLUGIN_MARKETPLACE_ENABLED=true` 的新安装实例为 `accepted`。公开演示站为 `acknowledged`。其他任何值都按 `pending` 处理。

此选项只能在 `app.ini` 中或通过对应的环境变量设置。环境变量在每次启动时都会覆盖 `app.ini`，包括管理员在 Web 界面中给出的答复。恢复备份时会保留本节点已保存的值，完整恢复也是如此，因此对于尚未允许这些请求的节点，恢复不会允许它们。尚未答复的节点仍会等待答复；已选择不允许的节点在备份打开 [MarketplaceEnabled](#marketplaceenabled) 时会再次被询问。只有本节点没有保存值时，完整恢复才会采用备份中的值。

## MarketplaceSources

- 类型：`[]string`
- 默认值：空

额外插件目录的 URL，按合并顺序排列。官方目录 `https://plugins.nginxui.com/v1/index.json` 始终会被读取，并排在其他目录之前。目录来源在插件页面的市场标签页中管理。

## TrustedPublicKeys

- 类型：`[]string`
- 默认值：空

可信发布者的 minisign 公钥，每一项后面可以加一个空格和发布者名称。使用这些密钥签名的安装包以 `community` 级别安装，上传或复制到离线目录的安装包也是如此。在偏好设置中显示为 **可信发布者**。

## AllowCommunityPlugins

- 类型：`boolean`
- 默认值：`true`

允许安装 `community` 级别的插件，每次安装前都需要确认。

## AllowUploads

- 类型：`boolean`
- 默认值：`true`

允许安装通过浏览器或命令行上传的安装包。

## AutoUpdate

- 类型：`boolean`
- 默认值：`false`

在申请的权限不变时，自动更新 `official` 和 `verified` 级别的插件。

## AllowInsecureDownloadURL

- 类型：`boolean`
- 默认值：`false`

接受明文 `http` 的目录地址和下载地址。仅用于可信网络中的私有目录。

## DeveloperMode

- 类型：`boolean`
- 默认值：`false`

允许从任何来源安装未签名的插件。仅在开发插件时开启，切勿在生产节点上使用。

## MemoryLimitMB

- 类型：`int`
- 默认值：`0`（不限制）

每个插件进程的内存上限，单位 MiB。插件自身申请的上限更小时，以插件的为准。仅在使用 cgroup v2 的 Linux 上生效。

## CPUPercent

- 类型：`int`
- 默认值：`0`（不限制）

每个插件进程的 CPU 上限，以单核的百分比表示：`100` 即一个核心。插件自身申请的上限更小时，以插件的为准。仅在使用 cgroup v2 的 Linux 上生效。

## CgroupRoot

- 类型：`string`
- 默认值：`/sys/fs/cgroup`

执行资源限制所用的 cgroup v2 挂载点。每个插件对应 `<CgroupRoot>/nginx-ui/plugins/<id>`。此选项只能在 `app.ini` 中或通过环境变量设置。
