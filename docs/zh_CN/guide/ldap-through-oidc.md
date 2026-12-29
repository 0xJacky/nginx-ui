# LDAP 与 Active Directory

Nginx UI 本身不直接连接 LDAP 服务器。如需使用 LDAP 或 Active Directory 账户登录，请在中间部署一个身份提供商：由它读取目录并校验密码，Nginx UI 则通过 [OpenID Connect](./config-oidc) 让用户登录。

```mermaid
flowchart LR
  accTitle: 身份提供商位于 Nginx UI 与目录之间
  accDescr: 浏览器打开 Nginx UI，并在身份提供商处登录。Nginx UI 与身份提供商使用 OpenID Connect。只有身份提供商通过 LDAPS 访问 LDAP 或 Active Directory。
  B["浏览器"] --> U["Nginx UI<br/>用户、角色"]:::ui
  B -->|"登录"| P["身份提供商<br/>登录、MFA"]
  U <-->|"OpenID Connect"| P
  P -->|"LDAPS"| L["LDAP / AD<br/>账户、组"]
```

本指南使用 [authentik](https://goauthentik.io)。菜单名称以 authentik 2026.11 为准，其他版本可能有所不同。使用其他产品时，参阅[其他提供商](#other-providers)。

最终效果：

- 用户使用目录账户登录，Nginx UI 在首次登录时创建对应的用户；
- 目录组 `nginx-ui-admins` 的成员是[管理员](./user-roles)；
- `nginx-ui-users` 的成员是只读用户；
- 其他人都会被拒绝。

## 准备工作 {#before-you-start}

- 在目录中创建这两个组并添加成员。
- 创建一个可以读取用户和组的服务账户。只需要读取权限。
- 在 Nginx UI 中至少保留一个设有密码的本地管理员。目录或提供商不可用时，您需要用它登录。
- 确认 Nginx UI 服务器可以访问提供商，提供商可以访问目录。

示例使用 `authentik.example.com`、`nginx-ui.example.com` 和域 `example.com`。

## 1. 将 authentik 连接到目录 {#_1-connect-authentik-to-the-directory}

在管理界面中打开 **Directory** > **Federation and Social login**，创建一个来源并选择 **LDAP Source**。开启 **Sync users** 和 **Sync groups**。

### Active Directory {#active-directory}

| 字段 | 值 |
|---|---|
| Server URI | `ldaps://dc1.example.com` |
| TLS Verification Certificate | 域的 CA。留空时不会校验证书 |
| Bind CN | `authentik@example.com` |
| Base DN | `DC=example,DC=com` |
| User Property Mappings | 所有以 `authentik default LDAP` 和 `authentik default Active Directory` 开头的项 |
| Group Property Mappings | `authentik default LDAP Mapping: Name` |
| User object filter | `(&(objectClass=user)(!(objectClass=computer)))` |
| Group object filter | `(objectClass=group)` |
| Lookup using a user attribute | 开启 |
| Group membership field | `memberOf:1.2.840.113556.1.4.1941:` |
| User membership attribute | `distinguishedName` |
| Object uniqueness field | `objectSid` |

成员字段中的长数字会让 Active Directory 解析嵌套组。因此，如果某个组是 `nginx-ui-admins` 的成员，该组中的用户也会成为管理员。

不要使用账户的主要组（通常是 `Domain Users`）：Active Directory 不会在 `memberOf` 中列出它。

### OpenLDAP {#openldap}

具体的值取决于目录的架构。对于 `groupOfNames` 类的组（其 `member` 属性保存每个用户的 DN），可以从以下配置开始：

| 字段 | 值 |
|---|---|
| Server URI | `ldaps://ldap.example.com` |
| Bind CN | `cn=authentik,ou=services,dc=example,dc=com` |
| Base DN | `dc=example,dc=com` |
| User Property Mappings | 所有以 `authentik default LDAP` 和 `authentik default OpenLDAP` 开头的项 |
| Group Property Mappings | `authentik default OpenLDAP Mapping: cn` |
| User object filter | `(objectClass=inetOrgPerson)` |
| Group object filter | `(objectClass=groupOfNames)` |
| Lookup using a user attribute | 关闭 |
| Group membership field | `member` |
| User membership attribute | `distinguishedName` |
| Object uniqueness field | `entryUUID` |

`posixGroup` 类的组在 `memberUid` 中列出用户名，请参阅 [authentik 的 LDAP 文档](https://docs.goauthentik.io/users-sources/sources/protocols/ldap/)中关于 `memberUid` 的说明。

### 密码与已移除的账户 {#passwords-and-removed-accounts}

- 在 **Flows and Stages** > **Stages** 中打开登录流程的密码阶段，确认已选择 **User database + LDAP password**。这样 authentik 会向目录校验每个密码。
- 开启 **Delete Not Found Objects**，这样从目录中移除的账户也会从 authentik 中消失。

### 检查结果 {#check-the-result}

在来源的 **Sync** 标签页中运行同步。然后打开 **Directory** > **Users**，选择 `nginx-ui-admins` 的一个成员，检查两点：

- 用户名符合预期，例如等于 `sAMAccountName`；
- 列出了对应的组，且名称与您将要写入 Nginx UI 设置的名称完全一致。

两项都正确后再继续。后续步骤都依赖组名称。

## 2. 在 authentik 中创建应用 {#_2-create-the-application-in-authentik}

打开 **Applications** > **Applications**，选择 **New Application**。

1. **Application**：命名为 `Nginx UI`。slug（此处为 `nginx-ui`）会成为签发者 URL 的一部分。
2. **Provider type**：OAuth2/OpenID Connect。
3. **Provider**：
   - 记下 **Client ID** 和 **Client Secret**。
   - 添加 **Redirect URI** `https://nginx-ui.example.com/`，类型为 `Strict`。这是 Nginx UI 的根地址，末尾带斜杠。
   - 选择一个 **Signing Key**。不选择时，authentik 会用客户端密钥签名，Nginx UI 会拒绝这种令牌。
   - 在高级设置中，保持 **Include claims in id_token** 开启。Nginx UI 从 ID 令牌中读取用户组。
   - 保持 **Subject mode** 不变，以后也不要修改：Nginx UI 通过此标识符识别已创建的用户。
4. **Bindings**（可选）：以策略引擎模式 `Any` 绑定这两个组，这样 authentik 就会提前拒绝其他人。没有绑定时，所有 authentik 用户都可以打开该应用，只由 Nginx UI 拒绝他们。

默认的 `profile` scope 会在 `groups` 声明中发送用户所属组的名称，无需额外的映射。

## 3. 配置 Nginx UI {#_3-configure-nginx-ui}

将以下内容添加到 `app.ini`，然后重启 Nginx UI：

```ini
[oidc]
ClientId       = <client-id>
ClientSecret   = <client-secret>
Endpoint       = https://authentik.example.com/application/o/nginx-ui/
RedirectUri    = https://nginx-ui.example.com/
Identifier     = preferred_username
AutoCreateUser = true
GroupsClaim    = groups
AllowedGroups  = nginx-ui-users
AdminGroups    = nginx-ui-admins
```

- `Endpoint` 必须与 authentik 的签发者逐字符一致，包括末尾的斜杠。
- 使用 `Identifier = preferred_username` 时，Nginx UI 用户与 authentik 用户同名。
- 没有特殊理由时，不要使用 `email` 作为 Identifier：自 2025.10 版本起，authentik 默认将邮箱地址标记为未验证，Nginx UI 会拒绝这类地址。

::: warning 用户名必须不可自行修改
您自行添加到 Nginx UI 的用户按名称匹配。如果用户能够修改自己的 authentik 账户名，就可以改成其中某个用户的名称（例如 `admin`），并以该用户的身份登录。除非在系统设置中开启 **Allow users to change username**，authentik 不允许用户修改用户名。请保持关闭。
:::

各项设置的说明参阅[首次登录时创建用户](./config-oidc#creating-users-on-the-first-login)。也可以使用[环境变量](./env)设置。

## 4. 测试登录 {#_4-try-it}

请为每个账户使用单独的无痕窗口，避免受到现有登录状态的影响。

| 登录账户 | 预期结果 |
|---|---|
| `nginx-ui-admins` 的成员 | **用户管理** 中出现一个角色为管理员的新用户 |
| `nginx-ui-users` 的成员 | 出现一个角色为只读的新用户 |
| 不属于任何一个组的人 | 被拒绝，且不会创建用户 |
| 使用密码登录的本地管理员 | 与之前一样可以登录 |

## 日常使用 {#day-to-day}

| 目录中的变化 | 在 Nginx UI 中的影响 |
|---|---|
| 账户加入某个组 | authentik 下次同步之后，从下一次登录开始拥有访问权限 |
| 在两个组之间移动 | 下次同步后的第一次登录时更改角色 |
| 从两个组中移除 | 下次同步后的第一次登录会被拒绝 |
| 修改密码 | 从下一次登录开始生效 |
| 禁用或删除账户 | authentik 获知后无法再登录。已打开的 Nginx UI 会话会继续 |

Nginx UI 只在登录时询问提供商。已打开的会话最长持续 24 小时，访问令牌则持续到过期。**如需立即取消某人的访问权限，请在目录之外同时在 Nginx UI 中删除该用户**：这会结束其会话和令牌，之后仍可从回收站恢复该用户。如需将用户保留在列表中，可改为[禁用](./users#disable-a-user)。

在此方案中，第二因素由 authentik 负责，除非开启 [MFARequiredForSSO](./config-auth#mfarequiredforsso)。

## 已有的用户 {#users-you-already-have}

此前已存在的用户会保留密码和角色。如果名称与 authentik 用户名一致，此人可以用两种方式登录，但用户组不会改变该用户的角色。

如需改由用户组管理，请删除该用户，并在回收站中将其永久删除，然后让此人重新登录。新用户不会保留旧用户的访问令牌、Passkey 和其他个人设置。请不要对用于应急的本地管理员执行此操作。

## 无法登录时 {#when-it-does-not-work}

| 现象 | 可能的原因 |
|---|---|
| 登录页没有 **OIDC 登录** 按钮 | `ClientId`、`Endpoint` 或 `RedirectUri` 为空，或者 Nginx UI 无法使用该端点。日志中有具体原因 |
| 日志提示签发者 URL 不匹配 | `Endpoint` 与签发者不一致，通常只差末尾的斜杠 |
| 日志提示令牌使用了不支持的算法 | authentik 提供商中没有选择签名密钥 |
| authentik 提示重定向 URI 错误 | `RedirectUri` 与 authentik 中的 URI 不一致 |
| 账户在组中，却提示“Your account is not in a group that may use Nginx UI” | 组名称不一致、更改后来源尚未同步，或 ID 令牌中没有用户组 |
| “This Nginx UI user was deleted” | 回收站中的用户仍占用其名称。请[恢复](./users#delete-or-recover-a-user)或永久删除该用户 |

如需查看 Nginx UI 收到的内容，可使用 authentik 中提供商的预览功能，或解码一个 ID 令牌，查找 `groups` 和 `preferred_username`。

## 其他提供商 {#other-providers}

任何能够读取您的目录的 OpenID Connect 提供商都可以使用，只要它：

- 使用公开发布的密钥签名 ID 令牌，例如 RS256；
- 将用户组放在 **ID 令牌** 中，以字符串列表的形式作为顶层声明。Nginx UI 不读取 UserInfo 端点；
- 为每个账户提供稳定的 `sub`；
- 在用作 Identifier 时，发送用户无法自行修改的用户名。

将 `GroupsClaim` 设置为该声明的名称，并按提供商发送的原样填写用户组。根据提供商的不同，它可能是普通名称、`/nginx-ui-admins` 这样的路径、标识符，或完整的 DN。在 DN 中，每个逗号都要写成 `\,`：

```ini
AdminGroups = cn=nginx-ui-admins\,ou=groups\,dc=example\,dc=com
```

如果提供商需要额外的 scope 才会发送用户组，请将其添加到 [Scopes](./config-oidc#scopes)。
