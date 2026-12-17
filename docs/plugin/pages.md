---
outline: [2, 3]
---

# Static Pages

A plugin can show plain HTML pages without writing a bundle. Each page gets a
route in Nginx UI and is shown in a sandboxed frame.

```json [plugin.json]
"webapp": {
  "pages": [
    { "path": "status", "file": "pages/status.html", "title": { "en": "MyDNS Status", "zh_CN": "MyDNS 状态" } }
  ]
}
```

| Field | Meaning |
| --- | --- |
| `path` | Route of the page, below `plugins/<plugin id>/pages/`. Not empty. |
| `file` | The HTML file in the package, relative to the package root; it is served from the package's `pages/` directory. |
| `title` | Title of the page by language. Include at least `en`. |

Pages and a bundle can be combined in one plugin.

::: danger Breaking change: static pages are sandboxed
Static pages are no longer same-origin. They run in a frame with
`sandbox="allow-scripts"` and are served with
`Content-Security-Policy: sandbox allow-scripts`, so they have an opaque
origin and cannot lift the sandbox. The `nginx-ui:token` message is removed:
a page never receives a session token and must call its plugin through
`nginx-ui:http` instead. A page loses access to host `localStorage`, cookies,
the DOM and the REST API, and the sandbox also blocks forms, popups, downloads
and host modals. A page posts to `parent` with the target origin
`location.origin` and accepts only messages whose `event.source` is `parent`
and whose `event.origin` is `location.origin`. Messages from the page arrive
with origin `null`, so the host compares `event.source`; host replies carry
the Nginx UI origin.
A page that used any removed capability must be updated for the first release
that ships this sandbox: set `min_nginx_ui_version` to that release and raise
the plugin's major version.
:::

## Sandbox {#sandbox}

A static page runs in a frame with `sandbox="allow-scripts"`, and the static
route sends `Content-Security-Policy: sandbox allow-scripts` with the HTML
file. The page therefore has an opaque origin, both inside Nginx UI and when
the HTML file is opened directly:

- it cannot read the storage, cookies or DOM of Nginx UI;
- it cannot call the REST API of Nginx UI with the signed-in session;
- it cannot reach another plugin, only the HTTP endpoints of the plugin that
  owns the page.

`allow-scripts` keeps scripts working; `allow-same-origin` is never granted, so
the page cannot lift its own sandbox. The only way out is the message bridge
below. Nginx UI answers a theme message whenever the page is shown; an
`nginx-ui:http` call also requires the plugin to be loaded.

## Theme {#theme}

A page asks its parent for the current theme. The page's own origin is
opaque, but `location.origin` is still the Nginx UI origin, because Nginx UI
loads the page from a relative URL, so the page uses it as the target origin:

```js
parent.postMessage({ type: 'nginx-ui:theme' }, location.origin)

window.addEventListener('message', (event) => {
  if (event.source !== parent || event.origin !== location.origin || event.data?.type !== 'nginx-ui:theme')
    return
  document.documentElement.dataset.theme = event.data.theme
})
```

The answer is `{ type: 'nginx-ui:theme', theme }`, where `theme` is `light` or
`dark`. Nginx UI also sends the theme message on its own whenever the theme
changes. Do not assume an answer arrives at once or only once. Messages from
the page arrive with origin `null` and replies from the host carry the Nginx
UI origin, so the page checks both `event.source` and `event.origin`. Do not
target `*`: a site that frames the page file directly would then receive
every message the page sends, request paths and bodies included, and a page
that checks only `event.source` would accept that site's forged replies.

## Calling the Plugin {#calling-the-plugin}

A page calls the HTTP endpoints of its own plugin with an `nginx-ui:http`
message. The host adds the authentication, node and secure session headers and
forwards the request, so the page never holds a credential itself.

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

### Request

| Field | Type | Meaning |
| --- | --- | --- |
| `type` | string | Exactly `nginx-ui:http`. |
| `id` | string or number | Correlation id of at most 64 characters, echoed in the reply. |
| `method` | string | `GET`, `HEAD`, `POST`, `PUT`, `PATCH` or `DELETE`, upper case. |
| `path` | string | Path below the plugin's HTTP endpoints, see the rules below. |
| `body` | any JSON value | Optional request body. |

### Reply

| Field | Type | Meaning |
| --- | --- | --- |
| `type` | string | `nginx-ui:http`. |
| `id` | string or number | The id of the request. |
| `ok` | boolean | `true` when the endpoint answered with a 2xx status. |
| `status` | number | HTTP status of the response; `undefined` when no response arrived. |
| `data` | JSON or text | Response body of the endpoint, or its error body when `ok` is `false`; `undefined` when there is none, or when the host refused a redirect that left the plugin endpoints. |
| `error` | string | Why the call failed, present when `ok` is `false`. |

The host answers with an `ok: false` reply when the plugin is not loaded, the
path is refused or the request fails. Correlate replies by `id`: the page may
have several calls in flight, and the plugin may answer in any order.

### Path and Method Rules

- The path must be a string of at most 2048 characters. The limit covers the
  query string as well.
- It starts with exactly one `/` and may include a query string. A bare `/`
  addresses the root of the plugin endpoints. A raw `#` is refused in the path
  and in the query; `%23` is accepted as path data.
- The path part must not contain a raw backslash, a raw control character or
  a raw `//`. These rules apply to the path part only: the query may carry
  `//`, a whole URL or a backslash as data, so `?url=http://example.com` is
  accepted.
- Every `%` must start a well-formed `%HH` escape, in the path and in the
  query.
- The host validates the path twice: the raw form for structure and the
  percent-decoded form for meaning, because the browser resolves the raw form
  while nginx and Go consume the decoded form. The path part must therefore
  not contain a percent-encoded separator (`%2f`, `%2F`, `%5c`, `%5C`) at any
  decoding layer, including double and triple encodings, and must not decode
  to a `.` or `..` segment, raw or encoded (`%2e`, `%2e%2e`, `.%2e`, `%2e.`).
  An escape whose decoded bytes spell the literal text `2f` or `5c`, such as
  `%32%66`, is refused too: one more decoding layer would turn it into a
  separator. Encoded control characters and malformed UTF-8, including
  overlong encodings, are refused as well.
- The query may carry percent-encoded separators and dots as data, because it
  is not resolved as a path: `?next=%2Fsettings` is legitimate.
- Encode a segment that contains a reserved character with `encodeURIComponent`
  instead of writing the escape yourself, for example
  `/files/report%20(final).pdf` and `/search?q=a%2Fb`.
- The host resolves the path below `/api/plugins/<plugin id>/http/` and
  refuses a path that leaves that prefix. The prefix check alone is defense in
  depth: URL resolution keeps escapes encoded, so the decoded validation above
  is what refuses an encoded separator.
- Only the methods above are accepted, in upper case.
- The host sets the headers. A page cannot set custom headers, and the request
  and response bodies must be JSON or text; binary payloads are not supported.

A page cannot address another plugin or the REST API of Nginx UI. A call the
host refuses is not forwarded anywhere.

The plugin's HTTP endpoints may redirect only within their own HTTP prefix.
Nginx UI refuses a 3xx response whose `Location` leaves
`/api/plugins/<plugin id>/http/`, is absolute, or is protocol-relative, because
the browser would follow it with the host's own headers; the page receives an
`ok: false` reply instead.

## Migration from the Token Message {#migration-from-the-token-message}

::: danger Breaking change: the token message is removed
Earlier versions of this bridge answered `nginx-ui:token` with the signed-in
session token. That message is removed: Nginx UI logs a warning and sends
nothing. A page that used the token to call its plugin's HTTP endpoints sends
`nginx-ui:http` instead. A page that used it for the Nginx UI REST API has to
get what it needs from an HTTP endpoint of its own plugin. Pages that used
host storage, cookies, the DOM or the old same-origin frame must be migrated
to the sandbox rules above.
:::

This is a browser-runtime change, not a protocol change: `api_version` stays
`1`. Set `min_nginx_ui_version` to the first release that ships the sandbox,
so an older host does not run a page that expects it, and raise the plugin's
major version. The first release that enforces this is named at release time;
do not assume an earlier version has the sandbox even if it accepts the
manifest.
