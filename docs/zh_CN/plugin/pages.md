---
outline: [2, 3]
---

# 静态页面

插件无需编写浏览器包，也可以显示普通的 HTML 页面。每个页面在 Nginx UI 中都有一个路由，并在沙箱框架中显示。

```json [plugin.json]
"webapp": {
  "pages": [
    { "path": "status", "file": "pages/status.html", "title": { "en": "MyDNS Status", "zh_CN": "MyDNS 状态" } }
  ]
}
```

| 字段 | 含义 |
| --- | --- |
| `path` | 页面的路由，位于 `plugins/<插件 ID>/pages/` 之下。不能为空。 |
| `file` | 插件包中的 HTML 文件，相对于插件包根目录，并从插件包的 `pages/` 目录提供。 |
| `title` | 各语言的页面标题，至少包含 `en`。 |

一个插件可以同时使用页面和浏览器包。

::: danger 破坏性变更：静态页面进入沙箱
静态页面不再同源。页面运行在带 `sandbox="allow-scripts"` 的框架中，并随 HTML 下发 `Content-Security-Policy: sandbox allow-scripts`，因此具有不透明来源，无法自行解除沙箱。`nginx-ui:token` 消息已移除：页面不再获得会话令牌，必须通过 `nginx-ui:http` 调用自己插件的接口。页面无法再访问宿主的 `localStorage`、Cookie、DOM 和 REST API，沙箱还会阻止表单、弹窗、下载和宿主模态框。页面以 `location.origin` 为目标来源向 `parent` 发送消息，只接受 `event.source` 为 `parent` 且 `event.origin` 为 `location.origin` 的消息。页面消息到达时来源为 `null`，因此宿主比较 `event.source`；宿主回复携带 Nginx UI 的源。使用任何已移除能力的页面需要针对首个包含该沙箱的版本进行迁移：把 `min_nginx_ui_version` 设为该版本，并提升插件主版本号。
:::

## 沙箱 {#sandbox}

静态页面运行在带有 `sandbox="allow-scripts"` 的框架中，静态路由也会随 HTML 文件发送 `Content-Security-Policy: sandbox allow-scripts`。因此无论页面嵌入 Nginx UI，还是直接打开 HTML 文件，它都拥有不透明来源（opaque origin）：

- 它无法读取 Nginx UI 的存储、Cookie 或 DOM；
- 它无法使用已登录的会话调用 Nginx UI 的 REST API；
- 它无法访问其他插件，只能访问拥有该页面的插件自己的 HTTP 接口。

`allow-scripts` 让脚本可以运行；`allow-same-origin` 永远不会被授予，因此页面无法自行解除沙箱。唯一的出路是下面的消息桥接。页面显示期间 Nginx UI 就会应答主题消息；`nginx-ui:http` 调用还要求插件已加载。

## 主题 {#theme}

页面向父窗口请求当前主题。页面自身的来源是不透明的，但 Nginx UI 通过相对地址加载页面，所以 `location.origin` 仍是 Nginx UI 的源，页面以它为目标来源：

```js
parent.postMessage({ type: 'nginx-ui:theme' }, location.origin)

window.addEventListener('message', (event) => {
  if (event.source !== parent || event.origin !== location.origin || event.data?.type !== 'nginx-ui:theme')
    return
  document.documentElement.dataset.theme = event.data.theme
})
```

回复为 `{ type: 'nginx-ui:theme', theme }`，其中 `theme` 为 `light` 或 `dark`。主题变化时，Nginx UI 也会主动发送主题消息。不要假定回复会立即到达，或只到达一次。页面消息到达时来源为 `null`，宿主回复携带 Nginx UI 的源，因此页面同时检查 `event.source` 和 `event.origin`。不要以 `*` 为目标：直接嵌入该页面文件的站点会收到页面发出的每条消息，包括请求路径和请求体；只检查 `event.source` 的页面还会接受该站点伪造的回复。

## 调用插件 {#calling-the-plugin}

页面通过 `nginx-ui:http` 消息调用自己所属插件的 HTTP 接口。宿主会添加身份验证、节点和安全会话请求头并转发请求，因此页面自身从不持有凭据。

```html
<!doctype html>
<html>
<body>
<pre id="status">loading</pre>
<script>
  let nextId = 0

  function callPlugin(method, path, body) {
    const id = ++nextId
    return new Promise((resolve, reject) => {
      function onMessage(event) {
        if (event.source !== parent || event.origin !== location.origin || event.data?.type !== 'nginx-ui:http' || event.data.id !== id)
          return
        window.removeEventListener('message', onMessage)
        if (event.data.ok)
          resolve(event.data)
        else
          reject(new Error(event.data.error))
      }
      window.addEventListener('message', onMessage)
      parent.postMessage({ type: 'nginx-ui:http', id, method, path, body }, location.origin)
    })
  }

  parent.postMessage({ type: 'nginx-ui:theme' }, location.origin)
  window.addEventListener('message', (event) => {
    if (event.source === parent && event.origin === location.origin && event.data?.type === 'nginx-ui:theme')
      document.documentElement.dataset.theme = event.data.theme
  })

  callPlugin('GET', '/status?verbose=1')
    .then((reply) => {
      document.getElementById('status').textContent = JSON.stringify(reply.data)
    })
    .catch((error) => {
      document.getElementById('status').textContent = error.message
    })
</script>
</body>
</html>
```

### 请求

| 字段 | 类型 | 含义 |
| --- | --- | --- |
| `type` | string | 必须正好是 `nginx-ui:http`。 |
| `id` | string 或 number | 关联 ID，最多 64 个字符，会在回复中原样返回。 |
| `method` | string | `GET`、`HEAD`、`POST`、`PUT`、`PATCH` 或 `DELETE`，必须大写。 |
| `path` | string | 插件 HTTP 接口下的路径，规则见下文。 |
| `body` | 任意 JSON 值 | 可选的请求体。 |

### 回复

| 字段 | 类型 | 含义 |
| --- | --- | --- |
| `type` | string | `nginx-ui:http`。 |
| `id` | string 或 number | 请求的 ID。 |
| `ok` | boolean | 接口以 2xx 状态应答时为 `true`。 |
| `status` | number | 响应的 HTTP 状态；未收到响应时为 `undefined`。 |
| `data` | JSON 或文本 | 接口的响应体；`ok` 为 `false` 时为错误响应体；没有内容时为 `undefined`，宿主拒绝离开插件接口的重定向时也是 `undefined`。 |
| `error` | string | 调用失败的原因，`ok` 为 `false` 时存在。 |

插件未加载、路径被拒绝或请求失败时，宿主回复 `ok: false`。请通过 `id` 关联回复：页面可能同时有多个调用，插件也可能以任意顺序应答。

### 路径与方法规则

- 路径必须是字符串，最多 2048 个字符；该上限也包含查询字符串。
- 路径以正好一个 `/` 开头，可以包含查询字符串。单独的 `/` 指向插件接口的根。路径和查询中都不允许原始 `#`；`%23` 可作为路径数据使用。
- 路径部分不能包含原始反斜杠、原始控制字符或原始 `//`。这些规则只作用于路径部分：查询中可以携带 `//`、完整 URL 或反斜杠作为数据，因此 `?url=http://example.com` 会被接受。
- 路径和查询中的每个 `%` 都必须起始一个合法的 `%HH` 转义。
- 宿主会校验路径的两种形式：原始形式用于结构，百分号解码后的形式用于语义。浏览器解析原始形式，而 nginx 与 Go 使用解码后的形式。因此路径部分在任何解码层都不能包含百分号编码的分隔符（`%2f`、`%2F`、`%5c`、`%5C`），包括双重与三重编码；也不能解码出 `.` 或 `..` 片段，无论原始形式还是编码形式（`%2e`、`%2e%2e`、`.%2e`、`%2e.`）。解码后的字节拼出字面文本 `2f` 或 `5c` 的转义（例如 `%32%66`）也会被拒绝，因为再解码一层就会变成分隔符。编码的控制字符和非法 UTF-8（包括过长编码）同样会被拒绝。
- 查询中的百分号编码分隔符和点号可以作为数据，因为查询不按路径解析：`?next=%2Fsettings` 是合法的。
- 包含保留字符的片段应使用 `encodeURIComponent` 编码，而不是自行拼写转义，例如 `/files/report%20(final).pdf` 和 `/search?q=a%2Fb`。
- 宿主只在 `/api/plugins/<插件 ID>/http/` 之下解析路径，并拒绝离开该前缀的路径。仅靠前缀检查只是纵深防御：URL 解析会保留转义，因此真正拒绝编码分隔符的是上面的解码校验。
- 只接受上面列出的方法，且必须大写。
- 请求头由宿主设置。页面无法设置自定义请求头，请求体和响应体必须是 JSON 或文本，不支持二进制内容。

页面无法访问其他插件或 Nginx UI 的 REST API。被宿主拒绝的调用不会转发到任何地方。

插件的 HTTP 接口只能重定向到自己的 HTTP 接口前缀之内。如果 3xx 响应的 `Location` 离开 `/api/plugins/<插件 ID>/http/`、是绝对地址或协议相对地址，Nginx UI 会拒绝它，因为浏览器会带着宿主的请求头跟随该重定向；页面收到的是 `ok: false` 回复。

## 从令牌消息迁移 {#migration-from-the-token-message}

::: danger 破坏性变更：令牌消息已移除
旧版本的桥接会用 `nginx-ui:token` 返回已登录的会话令牌。该消息已被移除：Nginx UI 只记录一条警告，不再发送任何内容。以前使用该令牌调用插件 HTTP 接口的页面，请改用 `nginx-ui:http`。以前用它调用 Nginx UI REST API 的页面，需要改由插件自己的 HTTP 接口提供所需数据。以前依赖宿主存储、Cookie、DOM 或同源框架的页面，必须按上面的沙箱规则迁移。
:::

这是浏览器运行时的变更，不是协议变更：`api_version` 仍为 `1`。请把 `min_nginx_ui_version` 设为首个包含该沙箱的版本，以便较旧的宿主不会运行依赖该沙箱的页面，并提升插件主版本号。首个强制执行此变更的版本在发布时确定；不要假定更早的版本已经具备沙箱，即使它接受该清单。
