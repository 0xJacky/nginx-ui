---
outline: [2, 3]
---

# 密码文件

密码文件保存可以通过 HTTP 基本认证登录站点的用户。Nginx UI 负责管理这些用户，您在站点编辑器中为 server 或 location 选择文件。
密码文件列在 **密码文件** 页面中。

## 创建密码文件 {#create-a-password-file}

1. 打开 **密码文件**，点击 **创建密码文件**。
2. 填写 **名称**。**标识符** 由名称生成，用作文件名，例如 Nginx 配置目录中的 `nginx-ui/auth/staff.htpasswd`。标识符之后不能
   修改，因此重命名不会影响站点。
3. 选择 **密码哈希**。除非站点还会部署到[使用其他系统的节点](#password-hashes)，否则保持 **自动** 即可。
4. 点击 **创建**。
5. 为每个用户填写 **用户名** 和 **密码**，然后点击 **添加用户**。

Nginx 在每次请求时都会读取该文件。添加用户、修改密码或删除用户立即生效，无需重载。没有用户的文件不允许任何人登录。

用户名最多 64 个字符，可以使用字母、数字和 `. _ @ + -`，并以字母或数字开头。密码最多 128 字节。

如果页面把某个文件标记为 **缺失**，说明它已从磁盘上删除，Nginx 会拒绝使用它的站点的所有访客。添加用户会重新创建该文件。

## 删除密码文件 {#delete-a-password-file}

文件缺失时 Nginx 会拒绝所有访客，因此只有没有任何地方使用的密码文件才能删除。Nginx UI 会在站点（包括已禁用的站点）、`conf.d`、
`snippets`、`nginx.conf` 以及它们引用的所有文件中查找使用情况。无法解析的文件只要包含该密码文件的路径，就视为正在使用。如果某个
文件完全无法读取，Nginx UI 会拒绝删除密码文件。**被使用于** 列会列出相关的站点和文件。

## 保护站点 {#protect-a-site}

在编辑器中打开站点，在 **密码保护** 下选择文件，然后保存站点。

- **在 server 上** 设置时，对所有没有单独设置的 location 生效。
- **在 location 上**，您可以继承 server 的设置、不要求密码，或使用另一个文件。

Nginx UI 会添加以下指令：

```nginx
auth_basic "Restricted";
auth_basic_user_file nginx-ui/auth/staff.htpasswd;
```

您可以在指令中修改引号内的文字，选择其他文件时会保留它。

server 受保护时，ACME 质询的 location（`/.well-known/acme-challenge`）保持开放，以便证书可以续期。

::: warning 基本认证的局限
- 浏览器在每次请求中都会发送密码，因此只应通过 HTTPS 使用。
- 如果由 `return` 或 `rewrite` 指令响应请求，Nginx 不会要求密码，因为这些指令在检查之前执行。
- 同时使用[访问列表](./access-lists)的站点默认要求两者都满足。如果只需满足其中之一，参见 Nginx 的 `satisfy` 指令。
:::

## 已有的密码文件 {#existing-password-files}

Nginx UI 从不修改不是由它创建的密码文件。它只管理 Nginx 配置目录下 `nginx-ui/auth` 中的文件，其他目录中的同名文件不受管理。已经使用
这类文件的 server 或 location 会显示为 **自定义规则**。要改用受管理的文件，请先删除 `auth_basic` 和 `auth_basic_user_file` 指令。

## 密码哈希 {#password-hashes}

密码文件中只保存哈希。页面和下文的 API 从不返回哈希，也不会将其写入审计日志。这些文件与配置目录中的私钥等其他机密文件遵循相同的规则：
可以编辑配置的用户能在 **配置管理** 中打开它们，只读的服务令牌则不能；它们也包含在 Nginx 配置的备份中。

Nginx 能校验哪些格式取决于它所在的系统：

| 格式 | Linux（Debian、Alpine 等） | OpenWrt | macOS | Windows |
| --- | --- | --- | --- | --- |
| SHA-512（`$6$`） | 支持 | 不支持 | 不支持 | 不支持 |
| Apache MD5（`$apr1$`） | 支持 | 支持 | 支持 | 支持 |

**自动** 在 Linux 上使用 SHA-512，在 OpenWrt 和其他系统上使用 Apache MD5。这里以 Nginx 运行的系统为准，即使 Nginx UI 运行在容器中，
并控制另一个容器中或通过 SSH 连接的 Nginx，也是如此。已有的哈希在修改密码之前保持原格式。如果攻击者拿到了文件，Apache MD5 的防护
能力要弱得多，因此使用它时请设置较长的随机密码。

::: danger 使用其他系统的节点
站点及其密码文件会原样复制到节点。如果其中有节点运行 Windows、macOS 或 OpenWrt，请在添加用户之前选择 **Apache MD5**。SHA-512 密码在
这些系统上无法使用，而 Windows 版 Nginx 甚至会把哈希本身当作密码接受。
:::

不提供 bcrypt。并非所有 Linux 系统都支持它，而且 Nginx 在 worker 进程中为每个请求校验密码，较慢的哈希会拖慢其他请求。

## 集群 {#cluster}

站点同步到其他节点时，它使用的受管理密码文件会一并复制，包括只在站点引用的文件中指定的密码文件。之后对用户的修改会发送到相同的
节点。节点收到文件后会重载一次 Nginx。

节点在后台更新，因此页面上显示的修改可能尚未到达所有节点。某个节点无法更新时，您会收到包含节点和文件名称的通知。在节点更新之前，
**已删除的用户和旧密码在该节点上可能仍然有效**。Nginx UI 会在 30 秒后重试，之后逐渐拉长间隔，持续约 80 分钟，并在节点重新上线时
重新开始。已禁用的节点在重新启用后更新，在此之前不会发送通知。节点更新完成后，您会收到另一条通知。如果由于 Nginx UI 的数据库被锁定
而无法保存通知，则在数据库空闲后补发，约一小时后放弃。

Nginx UI 重启后不再继续重试。请把站点同步到该节点，或修改文件中的某个用户，以重新发送。

修改会发送到使用该文件的**站点**所在的节点。如果节点只在您自己部署的文件（例如 `conf.d` 中的文件）中使用它，则不会收到修改。删除密码
文件不会删除节点上的副本，除非该节点错过了此前对该文件的修改。

## API {#api}

| 方法 | 路径 | 请求体 |
| --- | --- | --- |
| `GET` | `/api/basic_auth_files` | |
| `POST` | `/api/basic_auth_files` | `name`、`slug`、`hash_format` |
| `POST` | `/api/basic_auth_files/:id` | `name`、`hash_format` |
| `DELETE` | `/api/basic_auth_files/:id` | |
| `POST` | `/api/basic_auth_files/:id/users` | `username`、`password` |
| `PUT` | `/api/basic_auth_files/:id/users/:username` | `password` |
| `DELETE` | `/api/basic_auth_files/:id/users/:username` | |

`hash_format` 为 `auto`、`sha512` 或 `apr1`。

修改操作需要带有 `api:write` 权限范围的访问令牌。

## 相关内容 {#related}

- [选择防护方式](./protect-sites)
- [访问列表](./access-lists)
- [节点与命名空间](./nodes-and-namespaces)
