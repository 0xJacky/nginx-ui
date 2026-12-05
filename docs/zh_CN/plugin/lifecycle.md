---
outline: [2, 3]
---

# 生命周期

本页跟随插件进程从启动到退出的全过程。它适用于带有 `server` 块的插件，没有 `server` 块的插件没有进程。

Nginx UI 用六个方法驱动生命周期，插件还可以选择实现第七个：

| 方法 | 类型 | 用途 |
| --- | --- | --- |
| `plugin.initialize` | 请求 | 握手：版本、能力、设置、权限。 |
| `plugin.initialized` | 通知 | 握手成功，插件可以调用宿主 API。 |
| `plugin.configure` | 请求 | 设置已更改。 |
| `plugin.settings.test` | 请求 | 测试候选设置，但不应用。可选，参见[测试设置](#testing-settings)。 |
| `plugin.ping` | 请求 | 健康检查。 |
| `plugin.shutdown` | 请求 | 完成进行中的工作，准备退出。 |
| `plugin.exit` | 通知 | 立即退出。 |

::: tip 提示
SDK 实现了所有这些方法，你只需提供设置变更和关闭时要做的事。
:::

## 握手 {#handshake}

启动进程后，Nginx UI 首先发送 `plugin.initialize`：

```json
{
  "jsonrpc": "2.0", "id": 1, "method": "plugin.initialize",
  "params": {
    "host": { "version": "2.7.0", "os": "linux", "arch": "amd64", "locale": "en" },
    "settings": {},
    "permissions": ["network"]
  }
}
```

- `settings` 是插件已保存的设置，首次安装时为 `{}`。
- `permissions` 是插件持有的权限。它总是与清单一致，因为 Nginx UI 不会启动权限尚待批准的插件。

插件用它实现的内容作答：

```json
{ "jsonrpc": "2.0", "id": 1, "result": { "api_version": 1, "capabilities": ["dns01"] } }
```

| 字段 | 含义 |
| --- | --- |
| `api_version` | 进程的协议代次，必须等于 Nginx UI 实现的代次 `1`。 |
| `capabilities` | 运行中的进程实现的能力。作为集合必须与清单的 `capabilities` 完全一致。 |
| `transports` | 插件提供的传输方式，例如 `["stdio", "grpc"]`。标准输入输出总是可用；列出 `grpc` 即启用 [gRPC 传输](./protocol.md#grpc-transport)。 |
| `rpc_socket`、`rpc_pipe`、`rpc_port`、`rpc_token` | gRPC 传输的监听位置，参见[通信协议](./protocol.md#grpc-transport)。 |
| `http_pipe`、`http_port` | Windows 上的插件提供 HTTP 接口的位置，参见 [HTTP 接口](./http.md#where-to-listen)。 |

`api_version` 为其他值，或者能力列表与清单有任何差异，握手都会失败。Nginx UI 最多等待 **10 秒**，因此请把启动时的工作（加载大型目录、预热缓存）控制在这个时间内，或者放到握手之后进行。

握手成功后，Nginx UI 发送 `plugin.initialized`。从这时起插件才可以调用[宿主 API](./host-api.md)，更早的调用可能会被拒绝。

## 设置 {#settings}

插件运行期间，每当用户保存插件的设置，Nginx UI 就会发送新的设置：

```json
{ "jsonrpc": "2.0", "id": 2, "method": "plugin.configure", "params": { "settings": { "timeout": 90 } } }
```

插件在后续调用使用新值之后回复 `{}`。握手时的设置不会作为 `plugin.configure` 调用重复发送，不过 Nginx UI 可能在握手后立即发送一次。`host.settings.get` 可以随时返回当前的设置。

### 测试设置 {#testing-settings}

设置表单中从来没有已存储的机密：Nginx UI 发给浏览器的只是占位内容（参见[设置](./manifest.md#settings)）。因此表单里的“测试”按钮无法发送机密本身。插件也不应提供这样的 HTTP 接口：机密回退为已存储的值，其余内容（例如要连接的地址）却取自请求。这样的接口会让调用者把已存储的机密发往自己指定的地址。

测试改由 Nginx UI 发起。插件在清单中声明 `settings_schema.test` 并实现 `plugin.settings.test`，即可启用：

```json
{
  "jsonrpc": "2.0", "id": 7, "method": "plugin.settings.test",
  "params": { "settings": { "url": "https://api.example.com", "api_key": "the stored key", "timeout": 30 } }
}
```

```json
{ "jsonrpc": "2.0", "id": 7, "result": { "ok": false, "message": "The API answered 401 Unauthorized." } }
```

- `settings` 是完整的：Nginx UI 已用已存储的机密替换占位内容，并用 schema 中的默认值补上缺失的值。这些值只用于本次测试，不要应用、保存，也不要写入日志。
- `ok` 表示这些设置是否可用。`message` 是给用户看的简短文字，会原样显示。
- 要指出某个设置项，就返回错误 `-32003`，并把 `data.field` 设为它的键，参见[错误](./protocol.md#errors)。Nginx UI 会把它显示为测试失败。
- `-32601`（方法不存在）告诉 Nginx UI 该进程无法测试，用户会看到插件无法测试自己的设置。

该调用通过标准输入输出传递。Nginx UI 最多等待 `settings_schema.test.timeout_seconds` 秒（不填或为 0 时为 15 秒，最多 60 秒），并且每个插件同一时间只运行一个测试。

::: danger 切勿回显机密
`message` 会显示在浏览器中。不要在其中放入凭据、请求头、请求体或响应体，也不要放入带有凭据的 URL。Nginx UI 会从消息中移除它所知道的机密值（包括原样形式及其 URL、Base64 和 JSON 形式），去掉控制字符，并截断到 512 个字符，但它无法识别机密的一部分或经过其他变换的机密。请用自己的话说明出了什么问题，例如“401 Unauthorized”或“connection refused”。
:::

#### 测试可以使用哪些机密 {#which-secrets-a-test-may-use}

测试使用浏览器发送的值。对于浏览器保留为占位内容的机密，**只有当它绑定的每个设置项都仍是已保存的值时**，Nginx UI 才会用已存储的设置补上它。否则测试会被拒绝，并提示用户重新输入机密。因此，测试永远不会把已存储的机密和设置中尚未保存的地址放在一起。

机密默认绑定其他所有设置项，除非它的 `bound_to` 列出了决定它发往何处的设置项：

```json [plugin.json]
{ "key": "api_key", "type": "secret", "display_name": "API key", "bound_to": ["url"] }
```

这样，用户修改 `timeout` 后仍可以用已存储的机密测试，但修改了 `url` 的测试需要重新输入机密。请列出所有可能改变机密去向的设置项：主机、端口、代理，以及决定端点的区域。对测试而言，不填写 `bound_to` 是安全的默认做法。

设置项的值与已保存的值不同时，就算作已修改。没有值时按 schema 的 `default` 计算；`""` 和空列表是独立的值，只彼此相等，以及与没有 `default` 的缺失值相等。如果绑定的设置项本身也是机密，只要为它输入了值就算作已修改，无论输入的是什么（只有在没有存储值时输入 `""` 才算未修改）：Nginx UI 从不把输入的机密与已存储的机密比较。

#### 保存会保留哪些机密 {#which-secrets-a-save-keeps}

保存使用同样的规则，但只针对机密的 `bound_to` 列出的设置项。以上面的清单为例，如果保存修改了 `url`，同时为 `api_key` 发送占位内容或省略 `api_key`，保存会以错误 `55034` 被拒绝，错误中会指出机密和设置项，并且不存储任何内容。生成的表单会在机密字段上显示这个错误，并提示用户重新输入机密。对该机密而言，新输入的机密（或用 `""` 清除机密）总会被接受；如果有多个已存储的机密绑定到被修改的设置项，每一个都需要重新输入。

向节点同步设置的集群控制端会发送它已存储的值，包括机密，因此只有当控制端完全没有某个绑定机密的值、而节点存储了它，并且某个绑定的设置项不同时，同步才会被拒绝。请在控制端上输入该机密，或关闭该插件的设置同步。

没有 `bound_to` 的机密在保存时不受绑定：保存与以前一样，任何设置项都可以在保留已存储机密的同时修改。因此，两条规则只在不填写 `bound_to` 时有区别：

| `bound_to` | 使用已存储机密的测试 | 保留已存储机密的保存 |
| --- | --- | --- |
| 不填写 | 其他任一设置项被修改时拒绝 | 允许 |
| 列出键 | 列出的设置项被修改时拒绝 | 列出的设置项被修改时拒绝 |

声明 `bound_to` 后，保存时这条路径也会被堵上。不声明的话，能保存设置的人仍然可以通过保存，把已存储的机密指向自己选择的地址，尽管同样修改的测试会被拒绝。

## 健康检查 {#health-checks}

进程运行期间，Nginx UI 每 **15 秒**发送一次 `plugin.ping`，并要求在 **5 秒**内收到 `{}`。连续 **3** 次没有回应，它就会终止进程，并按崩溃处理。

::: warning 注意
插件即使在忙于其他调用时也必须回应 ping。请独立于耗时工作处理 ping，至少也要优先处理它。SDK 会替你做到这一点。
:::

## 停止 {#stopping}

插件被禁用、卸载、更新、（`on_demand` 插件）空闲足够久，或 Nginx UI 关闭时，Nginx UI 会停止插件：

1. 发送 `plugin.shutdown`，最多等待 **5 秒**的回复。插件应利用这一步完成进行中的调用（包括未结束的 gRPC 调用和日志流），并拒绝新的调用，然后回复 `{}`。
2. 发送 `plugin.exit`，无论是否收到了回复。
3. 最多等待 **5 秒**让进程退出。
4. 终止进程。

收到 `plugin.exit` 后，插件应尽快退出，不再等待输入，并顺带关闭 gRPC 和 HTTP 监听，以状态码 `0` 退出。任何其他状态码，或者没有经过这些消息就退出，都视为崩溃。

## 崩溃与重启 {#crashes-and-restarts}

自行退出的 `resident` 进程视为崩溃。Nginx UI 会在 1、2、4、8 秒后以及之后每 16 秒重启它。5 分钟内崩溃 3 次后，它就不再尝试，并把插件标记为失败，直到有人手动重启。

`on_demand` 进程在首次需要时启动，在 `idle_timeout_seconds` 内没有调用后停止，下一次调用会再次启动它。没有人等待它时发生的崩溃不计入限制。

::: warning 注意
进程也可能在任何时刻不经停止流程就被终止，例如超出内存限制时。请不要依赖 `plugin.shutdown` 来保持数据目录中文件的一致性：先写入临时文件再重命名，或者使用能在崩溃后恢复的数据库。
:::

## 环境变量 {#environment}

Nginx UI 为进程设置以下变量：

| 变量 | 含义 |
| --- | --- |
| `NGINX_UI_PLUGIN_ID` | 插件 ID。 |
| `NGINX_UI_PLUGIN_API_VERSION` | Nginx UI 实现的协议代次，例如 `1`。 |
| `NGINX_UI_PLUGIN_DATA_DIR` | 只有本插件可以写入的目录的绝对路径。所有状态都保存在这里。 |
| `NGINX_UI_VERSION` | Nginx UI 的版本。 |
| `NGINX_UI_DEMO` | Nginx UI 作为公开演示运行时为 `1`，插件可以用占位内容代替演示环境无法提供的数据。否则不设置。 |
| `NGINX_UI_PLUGIN_HTTP_SECRET` | 提供 HTTP 接口的插件所用的密钥。参见 [HTTP 接口](./http.md)。 |

### 出站代理 {#outbound-proxy}

当 Nginx UI 配置了出站 HTTP 代理时，持有 `network` 权限的插件会通过 `HTTP_PROXY`、`HTTPS_PROXY` 和 `NO_PROXY`（及其小写形式）收到代理设置，大多数语言的标准 HTTP 客户端无需额外代码就会使用它。`NO_PROXY` 总是包含回环地址。这些变量在进程启动时读取，因此代理设置变更后，插件在下次启动时才会生效。没有 `network` 权限的插件永远不会收到它们。

## 资源限制 {#resource-limits}

在使用 cgroup v2 的 Linux 上，Nginx UI 可以限制插件进程的内存和 CPU 时间。运维人员在 **偏好设置 > 插件** 中设置限制，插件的 [`server.resources`](./manifest.md#resources) 提示值可以降低限制，但不能提高限制。每个插件运行在自己的组 `<cgroup 根目录>/nginx-ui/plugins/<插件 ID>` 中，并禁用交换空间。

超出内存限制的进程会被立即终止并按崩溃处理，因此持续超出限制的插件最终会被标记为失败。在无法强制执行限制的环境中（其他操作系统、权限不足、未委派 cgroup 的容器），插件在没有限制的情况下运行，其详情会说明限制未生效。

## 冲突的插件 {#conflicting-plugins}

两个[冲突](./manifest.md#dependencies-and-conflicts)的插件永远不会同时运行：

- 冲突的插件已启用时，启用插件会失败，错误信息会指出另一个插件，除非用户选择替换它（先禁用它）。
- 一步完成安装和启用的插件包，在冲突的插件已启用时保持禁用，除非选择了替换。
- 启动时，与保持启用的插件冲突的插件会被禁用，并记录一条指出另一个插件的错误。
