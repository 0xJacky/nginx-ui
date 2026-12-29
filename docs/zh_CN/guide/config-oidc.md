# OIDC（OpenID Connect）

本节介绍如何将 OpenID Connect 身份提供商（例如 Microsoft Entra ID）配置为 Nginx UI 的登录来源。

登录通过身份提供商的授权码流程完成。Nginx UI 将浏览器引导至提供商，提供商带着一次性授权码重定向回 `/api/oidc_callback`，Nginx UI 再用该授权码换取令牌，以识别用户。

如需使用 LDAP 或 Active Directory 的账户，参阅 [LDAP 与 Active Directory](./ldap-through-oidc)。

OIDC 登录自 `v2.3.3` 起提供。请在 `app.ini` 的 `[oidc]` 部分设置以下选项，或使用本页末尾列出的[环境变量](#entra-id-example)，然后重启 Nginx UI。Web 界面不显示这些选项。设置了 `Endpoint`、`ClientId` 和 `RedirectUri` 后，登录页会出现 **OIDC 登录** 按钮；完成登录还需要 `ClientSecret`。

登录必须在发起它的浏览器中完成，并且不晚于打开登录页后五分钟。Nginx UI 在该浏览器的 Cookie 中保存一个密钥，并向提供商发送由它派生的值：

- `nonce`：提供商必须在 ID 令牌中原样返回。OpenID Connect 要求每个提供商都这样做。缺少 `nonce`，或 `nonce` 属于另一次登录时，登录会被拒绝。
- PKCE 质询（`S256`）：当提供商在 `/.well-known/openid-configuration` 的 `code_challenge_methods_supported` 中列出 `S256` 时发送。其他提供商不使用 PKCE 也能正常工作，此时仅由 `nonce` 将登录与浏览器绑定。

这些都无需配置。升级 Nginx UI 时正在进行的登录会被拒绝一次，从登录页重新发起即可。

## Endpoint
- 类型：`string`

OpenID Connect 提供商的签发者 URL，例如 `https://login.microsoftonline.com/<tenant-id>/v2.0`。
Nginx UI 从此 URL 获取提供商的 `/.well-known/openid-configuration`，因此服务器必须能够访问它。如果在 **偏好设置** > **HTTP** 中设置了 **HTTP 代理**，这些请求会经由该代理。

## ClientId
- 类型：`string`

在提供商处注册的应用（客户端）ID。

## ClientSecret
- 类型：`string`

应用（客户端）密钥。请妥善保密。

## RedirectUri
- 类型：`string`

登录后提供商重定向到的 URL，例如 `https://nginx-ui.example.com/`。
它必须与在提供商处注册的某个重定向 URI 一致。

请将它指向 Nginx UI 的根地址：提供商将浏览器带回界面，再由登录页将 code 和 state 提交到 `/api/oidc_callback`。

也可以使用 API 路径，例如 `https://nginx-ui.example.com/api/oidc_callback`，末尾不带斜杠。此时 Nginx UI 会先完成登录，再将浏览器引导至登录页。

## Scopes
- 类型：`string`

以空格分隔的请求 scope。留空时，Nginx UI 请求 `openid profile email`。
设置后，该值会完全取代默认值，因此请自行包含 `openid`（如果用作 Identifier 的声明需要，还要包含 `email` 或 `profile`），例如 `openid profile email`。

## Identifier
- 类型：`string`

ID 令牌中的一个声明，其值必须等于 Nginx UI 用户名，例如 `sub`、`email`、`preferred_username`、`oid` 或 `upn`。
该用户必须已存在于 Nginx UI 中，除非您允许 OIDC [创建用户](#creating-users-on-the-first-login)。
Nginx UI 用户名最长 255 个字符，因此可以容纳完整的邮箱地址或 UPN。

设置了 Identifier 时，只使用该声明。如果该声明缺失、不是字符串或为空，登录会被拒绝，错误信息会指出该声明；不会回退到其他声明。

Identifier 为空时，Nginx UI 按以下顺序使用第一个存在的声明：

1. `email`，仅当提供商将其标记为已验证时（见下文）
2. `sub`

Nginx UI 从不使用 `name` 等显示名称声明，`preferred_username` 也只在您明确配置时使用，因为许多提供商允许用户自行选择或修改它。只有当提供商保证 `preferred_username` 唯一且由提供商控制时，才应使用它。

只要用户是由 `email` 声明确定的（无论是配置为 Identifier，还是默认选中），提供商就必须同时发送值为 `true` 的 `email_verified`（也接受字符串 `"true"`），否则登录会被拒绝。如果 `email` 存在但未验证，而您希望按 `sub` 匹配，请将 Identifier 设置为 `sub`。

登录被拒绝或找不到对应用户时，错误响应中会包含 `identifier`、`resolved_by` 和 `resolved_username`，便于排查映射问题。

## TrustUnverifiedEmail
- 类型：`bool`
- 默认值：`false`
- 版本：`>= v2.9.5`

即使提供商没有发送 `email_verified=true`，也接受 `email` 声明作为标识符。
有些提供商（例如 Microsoft Entra ID）从不发送 `email_verified`。对于这类提供商，建议使用 `sub`、`oid` 或 `preferred_username` 等稳定的声明。
只有在确定提供商不允许用户设置不属于自己的邮箱地址时，才应启用此选项：任何人只要能让提供商签发带有匹配 `email` 值的令牌，就能以该 Nginx UI 用户的身份登录。

## 首次登录时创建用户 {#creating-users-on-the-first-login}

默认情况下，管理员需要先添加每个用户，用户才能登录。使用以下设置后，Nginx UI 会在提供商账户首次登录时自行创建用户。此功能自 `v3.3.0` 起提供。

```ini
[oidc]
AutoCreateUser = true
GroupsClaim    = groups
AllowedGroups  = nginx-ui-users
AdminGroups    = nginx-ui-admins
```

`nginx-ui-admins` 的成员成为管理员，`nginx-ui-users` 的成员成为[只读用户](./user-roles)，其他人都会被拒绝。

::: warning
管理员可以修改 Nginx 配置，并在宿主机上打开终端。请只在 `AdminGroups` 中列出其成员可以拥有这些权限的组。只读用户仍能看到完整的配置。
:::

### AutoCreateUser
- 类型：`bool`
- 默认值：`false`

当被允许的账户登录且没有匹配的用户时，创建本地用户。
`AllowedGroups` 和 `AdminGroups` 都为空时，此选项不生效，否则提供商中的所有人都会获得账户。

### GroupsClaim
- 类型：`string`
- 默认值：`groups`

ID 令牌中列出账户所属用户组的声明。它必须是顶层声明，值为字符串或字符串列表；不会读取 UserInfo 端点。许多提供商需要您添加 scope 或声明映射后才会发送它，此时可能还需要将该 scope 添加到 [Scopes](#scopes)。

### AllowedGroups
- 类型：`string`，以逗号分隔

```ini
[oidc]
AllowedGroups = nginx-ui-users, web-team
```

其成员可以获得用户的组。匹配其中一个组即可。名称必须完全一致，区分大小写。名称中的逗号写作 `\,`，例如 `cn=nginx\,ou=groups\,dc=example\,dc=com`。

### AdminGroups
- 类型：`string`，以逗号分隔

其成员为管理员的组，写法与 `AllowedGroups` 相同。无需在 `AllowedGroups` 中重复列出。

- 设置了 `AdminGroups` 时，以这种方式创建的每个用户，其角色在 **每次登录** 时都由用户组决定。在用户管理中更改的角色只保持到下次登录。
- 登录时更改的角色会立即应用于该用户的所有会话。在两次登录之间，Nginx UI 不会询问提供商，因此退出该组的账户在下次登录之前仍是管理员；会话最长持续 24 小时。如需立即生效，请在 Nginx UI 中更改角色，或[禁用](./users#disable-a-user)、删除该用户。
- 没有设置 `AdminGroups` 时，创建的用户为只读。管理员可以在用户管理中更改角色，更改后会保持不变。
- 最后一个已启用的管理员即使退出该组也会保留角色，日志中会有说明。但这并不保证能够登录：如果该用户由 OIDC 创建，并且退出了 **所有** 组，或者提供商不再发送用户组，其下一次 OIDC 登录会被拒绝。除非有管理员为其设置过密码，否则可能没有人能以管理员身份登录。[`reset-password`](./reset-password) 命令可以恢复实例。为避免这种情况，请保留一个使用密码登录的管理员。

### 所创建用户的行为 {#how-created-users-behave}

- **只属于一个提供商账户。** Nginx UI 会将签发者和 `sub` 声明与用户一起保存。即使另一个账户之后获得了相同的用户名，也无法登录该用户。如果用户名在提供商处发生变化，该账户仍使用原来的 Nginx UI 用户和旧名称。
- **每次登录都会检查用户组。** 账户退出所有这些组后，下一次登录会被拒绝。关闭 `AutoCreateUser` 后也是如此，因此只要这类用户还存在，就请保留用户组设置。已打开的会话最长持续 24 小时，访问令牌持续到过期；如需立即结束两者，请在 Nginx UI 中[禁用](./users#disable-a-user)或删除该用户。
- **没有密码。** 密码登录会被拒绝，仅使用 Passkey 登录也会被拒绝。用户也无法自行设置密码；管理员可以在用户管理中设置密码，之后这两种方式都可以使用。`reset-password` 命令只影响初始用户。
- **MFA** 与其他 OIDC 登录相同：要求 MFA 且开启了 [MFARequiredForSSO](./config-auth#mfarequiredforsso) 时，首次登录会直接进入第二因素的绑定流程。未开启时，由提供商负责 MFA。从用户资料页面绑定时需要输入当前密码，因此需要管理员先设置密码。

### 已存在的用户 {#users-that-already-exist}

- 管理员添加的用户与之前一样工作：按用户名匹配，用户组设置（包括 `AdminGroups`）对其不生效。
- 被禁用的用户保持禁用状态，登录会被拒绝。
- 被删除的用户保持删除状态，不会以其名称创建新用户。请从回收站恢复该用户，或将其永久删除，让该账户以新用户重新开始。
- 名称与现有用户仅大小写不同、开头或末尾有空格、包含不可见字符或超过 255 个字符时，不会创建用户。
- 不会根据未验证的邮箱地址创建用户，即使开启了 `TrustUnverifiedEmail`。这种情况请使用其他 [Identifier](#identifier)。

如果更换提供商，或其签发者 URL 发生变化，已创建的用户将不再匹配。请将其永久删除，以便在下次登录时创建新用户。

## Entra ID 示例 {#entra-id-example}

```ini
[oidc]
ClientId     = <application-id>
ClientSecret = <client-secret>
Endpoint     = https://login.microsoftonline.com/<tenant-id>/v2.0
RedirectUri  = https://nginx-ui.example.com/
Scopes       = openid profile email
Identifier   = preferred_username
```

在单租户 Entra ID 应用中，`preferred_username` 通常是用户主体名称（例如 `alice@example.com`）。Microsoft 的文档说明它可能发生变化，因此只有在 UPN 的更改由租户管理员控制时才应使用；`oid` 是不可变的替代选项。
Entra ID 不发送 `email_verified`，因此除非同时设置 `TrustUnverifiedEmail = true`，否则 `Identifier = email` 会被拒绝；启用之前请先了解 [TrustUnverifiedEmail](#trustunverifiedemail) 的风险。

请在 Entra ID 应用注册中注册重定向 URI（Authentication > Redirect URI，Web 平台）。
Entra ID 的授权码很长（约 1300 个字符）。Nginx UI 接受任意长度的授权码，因此不会出现截断或“Missing code or state”错误。

以上选项也可以使用环境变量设置：`NGINX_UI_OIDC_ENDPOINT`、`NGINX_UI_OIDC_CLIENT_ID`、`NGINX_UI_OIDC_CLIENT_SECRET`、`NGINX_UI_OIDC_REDIRECT_URI`、`NGINX_UI_OIDC_SCOPES`、`NGINX_UI_OIDC_IDENTIFIER`、`NGINX_UI_OIDC_TRUST_UNVERIFIED_EMAIL`、`NGINX_UI_OIDC_AUTO_CREATE_USER`、`NGINX_UI_OIDC_GROUPS_CLAIM`、`NGINX_UI_OIDC_ALLOWED_GROUPS`、`NGINX_UI_OIDC_ADMIN_GROUPS`。
