# 命令行接口

`nginx-ui ctl` 命令通过管理 API 管理正在运行的 Nginx UI 实例，自 `v2.5.3` 起提供。
它适用于基础设施即代码、配置即代码、部署自动化以及远程运维。

## 创建访问令牌 {#create-an-access-token}

1. 以管理员身份登录 Nginx UI。只读用户也可以创建令牌，但只能选择读取作用域。
2. 打开 **偏好设置** > **访问令牌**，点击 **创建令牌**。
3. 按最小权限原则选择作用域，并设置过期时间。
4. 立即复制令牌。Nginx UI 不会再次显示该令牌。

API 作用域如下：

| Scope | 访问权限 |
| --- | --- |
| `api:read` | 管理 API 的 `GET`、`HEAD`、`OPTIONS` 请求，[会执行操作的接口](#get-requests-that-act-on-something)和插件日志除外，已存储的密钥会被隐藏 |
| `api:write` | 管理 API 的变更请求，同时包含 API 读取权限，可读取除插件表单值以外的已存储密钥 |

另外两个作用域 `mcp:read` 和 `mcp:write` 供 [MCP 客户端](./mcp)使用。

### 读取令牌看不到的内容 {#what-a-read-token-does-not-see}

`api:read` 是只读角色，永远不会收到已存储的密钥。如果自动化任务需要导出私钥或读取其他已存储的凭据，请使用 `api:write` 令牌。

**脱敏的值。** 响应保持原有结构和所有非敏感字段，敏感值会替换为 `__NGINX_UI_REDACTED__`：

- 通知渠道的配置值；
- 站点健康检查的请求头值和请求体；
- 监控、探测与点击 URL 以及请求路径中的用户信息和查询参数值，检查错误、标题或通知引用这些 URL 时同样隐藏；
- DNS 域名中附带的 DNS 服务商凭据；
- 证书详情中的私钥。其中的证书内容只包含文件中的证书，不含同一文件中的私钥或其他内容。证书的验证选项（`challenge_config`）只显示 `credential_id` 和布尔值。

**地址。** 已保存的地址如果带有密码、令牌、查询参数或片段，只显示协议、主机和端口，例如 `http://proxy.example:3128`。无法确定主机时（例如地址缺少协议，或密码中含有未转义的 `/`、`?` 或 `#`），显示为 `__NGINX_UI_REDACTED__`。其他地址完整显示，除非路径中的 `@` 导致无法判断。写在路径中的密钥不会被识别。

- 适用于设置中的代理、镜像和接口地址，ACME 账户的代理和 CA 地址，自动备份的 S3 端点，以及插件目录地址；错误或通知引用这些地址时也一样。地址不是有效 URL 时，相关错误只说明这一点。
- 插件、同步和检查的状态消息中的地址同样如此：封锁列表来源和上游发现的最近消息、证书部署的消息、插件和 DDNS 的最近错误、与其他节点同步的结果，以及上游检查的消息。
- 有内容被隐藏的插件目录地址末尾会带一个短标记，例如 `#1f0c9ab24d7e`，用于区分相似的地址。在插件市场接口的 `source` 参数中，请原样传回该地址。Nginx UI 重启后标记会改变。

**敏感文件。** 读取敏感文件会返回 `403` 和错误码 `40019`。适用于 `GET /api/config`、`GET /api/sites/:name`、`GET /api/streams/:name`、`GET /api/snippets/:file`，以及通过 `GET /api/templates/block/:name?origin=custom` 渲染。敏感文件包括：

- `.key` 和 `.htpasswd` 文件；
- 任何包含 PEM 或 PGP 私钥块的文件；
- Nginx 配置在 `ssl_certificate_key`、`ssl_password_file`、`ssl_key_log`（含 `proxy_`、`grpc_`、`uwsgi_` 等模块前缀的变体）、`ssl_session_ticket_key`、`ssl_ech_file`、`quic_host_key`、`auth_basic_user_file` 或 `auth_jwt_key_file` 中引用的文件。配置按 Nginx 自身的读取方式解析，并跟随每一条 `include`。

这些文件在配置历史中的版本也会被隐藏，片段列表和模板列表对这类片段只以文件名显示，不含其头部信息。配置目录下的日志文件同样会被拒绝，搜索配置列表时也不会匹配其内容（远程节点版本较旧时除外）。证书和其他配置文件仍可读取。

**对话和日志。**

- 读取助手对话（`GET /api/llm_sessions`、`GET /api/llm_sessions/:session_id` 和 `GET /api/llm_messages`）会返回 `403`，因为对话是自由文本，其中可能引用配置和凭据。
- 读取较早的日志行（`GET /api/nginx_log/entries`）也会返回 `403`。

**远程节点**（`X-Node-ID`）。

- 如果节点的版本无法确认已执行敏感文件规则，读取该节点的任何文件、站点、Stream 或片段，以及搜索其配置、站点或 Stream 列表，都会返回 `403` 和错误码 `40304`，直到该节点升级。该节点的片段列表和模板列表对所有片段只以文件名显示，不含其头部信息。
- 订阅节点的站点导航 WebSocket 会返回 `403` 和错误码 `40301`，因为控制端不会对该订阅的内容进行脱敏。请改用 `GET /api/site_navigation`。

### 所有令牌都看不到的内容 {#what-no-token-sees}

以下规则适用于所有服务令牌，包括 `api:write`：

- DNS 凭据、ACME 账户和自动备份接口会省略凭据字段，包括 S3 密钥和插件存储后端的表单值（`storage_config`）。
- 站点健康检查中插件探测类型的表单值（`probe_config`）会替换为 `__NGINX_UI_REDACTED__`，因为该表单由插件定义，其中任何值都可能是凭据。保存健康检查时，原样提交读取到的 `probe_config`（每个值仍为占位符）或省略 `probe_config`，只要探测类型和探测目标 URL 不变，就会保留已存储的值。如需修改探测类型、探测目标或任何一个值，请提交全部值；占位符与其他值混合提交会被拒绝。
- 实时日志（`GET /api/nginx_log`）会将 `token`、`X-Secure-Session-ID` 等凭据参数的值替换为 `[REDACTED]`，并略去未读取到开头的那一行的剩余部分。远程节点的版本较旧时，`api:write` 令牌收到的日志不会被替换。

这只会让这些值不出现在 API 响应中，并不限制 `api:write` 令牌的其他能力，例如导出备份。这样的备份不包含本安装的凭据，参阅[服务令牌创建的备份](./config-backup#backups-made-with-a-service-token)。

### 会执行操作的 GET 请求 {#get-requests-that-act-on-something}

有些接口虽然是 `GET` 请求，却会执行操作，多数是因为需要打开 WebSocket。这些接口需要 `api:write` 令牌，对 `api:read` 令牌返回 `403`，通过 `X-Node-ID` 访问时也一样：

| 接口 | 作用 |
| --- | --- |
| `/api/domain/:name/cert`、`/api/nodes/:id/domain/:name/cert` | 为本节点或其他节点签发证书 |
| `/api/certs/:id/revoke` | 吊销证书 |
| `/api/sites/:name/https` | 签发证书并为站点启用 HTTPS |
| `/api/backup` | 创建备份 |
| `/api/llm_messages` | 打开某个文件的助手对话，没有时会创建 |
| `/api/geolite/download` | 替换 GeoLite 数据库 |
| `/api/system/restart`、`/api/upgrade/perform` | 重启或升级 Nginx UI |

插件日志（`GET /api/plugins/:id/logs`）不会执行操作，但同样需要管理员权限或 `api:write` 令牌，因为插件可能把密码或令牌写进日志。`v3.6.1` 及更早版本接受 `api:read` 令牌；用它读取插件日志的自动化任务需要改用 `api:write` 令牌。在集群中，请升级接收请求的节点：已升级的节点无法得知是谁向旧版本节点发出了请求。

Nginx UI 自身的日志会重复插件写入的内容。实时日志会拒绝 `api:read` 令牌查看其日志文件（`info.log`、`error.log` 及其备份），以及其输出被重定向到的文件，但无法识别系统日志等副本，也无法识别通过 SFTP 读取的日志。请不要把这些文件放在任何可读取日志的目录中：默认日志所在目录、Nginx prefix 目录，以及 [LogDirWhiteList](./config-nginx#logdirwhitelist)。

`api:read` 令牌访问远程节点（`X-Node-ID`）时，如果途中的服务器可能把路径读成另一个接口，请求会被拒绝，返回 `400` 和错误码 `40003`。这类情况包括再次解码路径、在名称中的 `?` 或 `#` 处截断，以及把反斜杠当作斜杠，例如 `/api/sites/a%252fhttps` 和 `/api/sites/a%3Fb/logs`。包含控制字符的名称，以及超过 8 KB 且含有转义字符的路径也会被拒绝。其他名称照常转发。

### 其他限制 {#other-limits}

MCP 作用域与 API 作用域彼此独立。授予 `mcp:write` 不会获得管理 API 访问权限，授予 `api:write` 也不会获得 MCP 访问权限。

使用服务令牌打开的 WebSocket，会在令牌被吊销、轮换或过期时关闭，也会在其创建者被禁用、删除或更改角色时关闭。

服务令牌无法执行交互式账户的安全操作，无法创建或修改交互式用户、显示受保护的设置、管理其他服务令牌，也无法打开 Web 终端。
`api:read` 作用域可以列出和查看用户，但用户的创建、修改、删除和恢复需要已认证的交互式管理员会话。

服务令牌永远无法完成二次验证，因此 `api:write` 令牌只能在管理员已信任的范围内管理插件。令牌可以安装、更新和启用由 `official` 或 `verified` 密钥签名的插件包，也可以停用或卸载任意插件；但不能安装或启用 `community` 或 `unsigned` 插件包（包括市场中的社区插件和由受信任发布者签名的插件包），不能通过 `author_public_key` 指定签名密钥，不能批准插件申请的权限（权限尚未批准的插件会保持停用，直到管理员批准），不能把 `community` 插件推送到集群节点或设为自动同步，不能修改插件市场源，不能答复[插件市场请求](./config-plugin#marketplace-requests)的询问或关闭其提示，也不能修改决定可安装内容的设置：插件部分的 `developer_mode`、`allow_community_plugins`、`allow_insecure_download_url`、`allow_uploads`、`trusted_public_keys`、`marketplace_enabled`、`marketplace_sources` 和 `default_sync_policy`，以及 http 部分的 `github_proxy`（托管在 GitHub 上的插件目录和插件包经由它获取）。通过 `X-Node-ID` 访问远程节点时，令牌无法在该节点上安装、更新、启用或同步插件，也无法修改其插件市场源、答复其插件市场请求的询问或关闭其提示、保存其插件设置或 GitHub 代理；停用、卸载等其他插件管理接口仍会被转发。

服务令牌对[插件 HTTP 接口](/zh_CN/plugin/http)（`/api/plugins/<插件 ID>/http/`）的请求不会被转发。使用 `X-Node-ID` 或 `--node-id` 时，即使令牌的作用域允许该请求，也会返回 `403` 和错误码 `40306`。请改用在该节点上创建的服务令牌直接调用该节点。

## 配置客户端 {#configure-the-client}

设置访问端点，并将令牌保存在仅自动化账号可读的文件中：

```bash
export NGINX_UI_CTL_ENDPOINT=https://nginx-ui.example.com
nginx-ui ctl --token-file /run/secrets/nginx-ui-token users list
```

端点也可通过 `--endpoint` 或 `NGINX_UI_CTL_ENDPOINT` 提供。
令牌可通过 `NGINX_UI_CTL_TOKEN`、`--token-file` 或 `--token-stdin` 提供。
建议优先使用密钥文件或标准输入，避免令牌出现在命令历史或进程参数中。

如果使用私有 CA 证书，请通过 `--ca-file` 传入 PEM 证书链。
使用 `--node-id` 可将支持的请求路由到指定集群节点。
请求在 30 秒后超时，可使用 `--timeout` 修改，例如 `--timeout 2m`。

### 交互式管理员令牌 {#interactive-administrator-token}

下文的部分命令不接受服务令牌，需要使用已登录管理员的会话令牌。Web 界面在 API 请求的 `Authorization` 请求头中发送该令牌，您可以用浏览器的开发者工具从中复制。它最长有效 24 小时，并在您退出登录或修改密码时失效。

`ctl` 无法完成二次验证。如果账户绑定了第二因素，修改用户或令牌的命令会返回 `401`，请改用 Web 界面。

## 常见操作 {#common-operations}

使用 `api:read` 服务令牌列出用户：

```bash
nginx-ui ctl --token-file /run/secrets/nginx-ui-token users list
```

使用[交互式管理员令牌](#interactive-administrator-token)创建用户：

```bash
nginx-ui ctl --token-file /run/secrets/admin-session-token users create \
  --name deploy-user --password-file /run/secrets/deploy-user-password
```

::: warning
`users create` 创建的是管理员。如需创建只读用户，请通过通用命令指定角色：

```bash
nginx-ui ctl --token-file /run/secrets/admin-session-token api \
  --method POST --data-file user.json users
```

其中 `user.json` 的内容为
`{"name": "viewer", "password": "<password>", "role": "read_only", "status": true}`。
:::

`users create` 接受的密码最长 20 个字符，Web 界面和 API 最长 72 个字符。

在跳过安装流程的部署中，预置用户环境变量仍可用于初始化首个用户。
安装完成后，请通过 Web 界面或使用交互式管理员令牌执行 `ctl users create` 来新增用户。
已启用双因素认证的管理员应使用 Web 界面，以便完成安全会话验证。

列出证书，并注册 Nginx UI 服务器上已存在的证书文件：

```bash
nginx-ui ctl --token-file /run/secrets/nginx-ui-token certificates list
nginx-ui ctl --token-file /run/secrets/nginx-ui-token certificates import \
  --name example.com \
  --cert /etc/nginx/ssl/example.com/fullchain.pem \
  --key /etc/nginx/ssl/example.com/privkey.pem
```

专用证书命令会从输出中移除证书与私钥 PEM 内容，避免 CI 日志泄露密钥材料。

检查证书的[迁移建议](./cert-migration)（例如 CA 已不再签发的设置），并忽略或修复它们：

```bash
nginx-ui ctl --token-file /run/secrets/nginx-ui-token certificates audit --include-ignored
nginx-ui ctl --token-file /run/secrets/nginx-ui-token certificates ignore \
  --cert 7 --rule ca_discontinued --reason "moving to another CA"
nginx-ui ctl --token-file /run/secrets/nginx-ui-token certificates unignore --id 3
nginx-ui ctl --token-file /run/secrets/nginx-ui-token certificates fix \
  --cert 7 --rule must_staple_unsupported
```

至少有一条建议需要处理时，`certificates audit` 以状态 `3` 退出，可用于在流水线中拦截。`--cert` 接受证书 ID，`--all-certs`
表示对所有证书忽略某条建议。在节点本机上，`nginx-ui cert audit`、`cert ignore`、`cert unignore` 和 `cert fix`
无需服务运行、也无需令牌即可完成同样的操作，详见迁移指南中的[命令行](./cert-migration#command-line)一节。

查看和控制 Nginx：

```bash
nginx-ui ctl --token-file /run/secrets/nginx-ui-token nginx status
nginx-ui ctl --token-file /run/secrets/nginx-ui-token nginx test
nginx-ui ctl --token-file /run/secrets/nginx-ui-token nginx reload
nginx-ui ctl --token-file /run/secrets/nginx-ui-token nginx restart
```

## 调用任意管理 API {#call-any-management-api}

通用 `api` 子命令可覆盖尚未提供专用命令的管理操作：

```bash
nginx-ui ctl --token-file /run/secrets/nginx-ui-token api 'sites?page=1'
nginx-ui ctl --token-file /run/secrets/nginx-ui-token api \
  --method POST --data-file site.json sites
```

路径会解析到 `/api` 之下。
查询字符串会被保留，但会拒绝绝对 URL，以防凭据被重定向到其他主机。
请求体和响应体大小限制为 16 MiB。

## 错误输出 {#errors}

API 拒绝请求时，`ctl` 会把 HTTP 状态码和错误消息写到标准错误，并以状态 `1` 退出。带有错误码的错误，末尾会附上作用域和错误码：

```text
Nginx UI API returned HTTP 403: service tokens are not accepted for the HTTP endpoints of a plugin on a remote node. Call that node directly with one of its own service tokens (middleware error 40306)
```

该行以日期和时间开头。如果响应中除消息外还有其他内容（例如未通过校验的字段），或者响应不是 JSON，`ctl` 会原样输出响应。脚本应根据作用域和错误码判断，而不是消息的措辞。

## 令牌生命周期 {#token-lifecycle}

列出、创建、轮换和吊销服务令牌需要[交互式管理员令牌](#interactive-administrator-token)。对于绑定了第二因素的账户，只有 `tokens list` 可用，请改在 **偏好设置** > **访问令牌** 中管理令牌：

```bash
nginx-ui ctl --token-file /run/secrets/admin-session-token tokens list
nginx-ui ctl --token-file /run/secrets/admin-session-token tokens create \
  --name ci --scope api:write --expires-at 2027-01-01T00:00:00Z
nginx-ui ctl --token-file /run/secrets/admin-session-token tokens rotate TOKEN_ID
nginx-ui ctl --token-file /run/secrets/admin-session-token tokens revoke TOKEN_ID
```

轮换会立即使旧令牌失效。吊销为永久操作。

## 相关文档 {#related}

- [用户与登录](./users)
- [用户角色](./user-roles)
- [MCP](./mcp)
- [证书迁移指南](./cert-migration)
