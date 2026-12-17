---
outline: [2, 3]
---

# 靜態頁面

外掛不需撰寫瀏覽器套件，也可以顯示一般的 HTML 頁面。每個頁面在 Nginx UI 中都有一個路由，並在沙箱框架中顯示。

```json [plugin.json]
"webapp": {
  "pages": [
    { "path": "status", "file": "pages/status.html", "title": { "en": "MyDNS Status", "zh_TW": "MyDNS 狀態" } }
  ]
}
```

| 欄位 | 意義 |
| --- | --- |
| `path` | 頁面的路由，位於 `plugins/<外掛 ID>/pages/` 之下。不能為空。 |
| `file` | 外掛套件中的 HTML 檔案，相對於外掛套件根目錄，並從外掛套件的 `pages/` 目錄提供。 |
| `title` | 各語言的頁面標題，至少包含 `en`。 |

一個外掛可以同時使用頁面和瀏覽器套件。

::: danger 破壞性變更：靜態頁面進入沙箱
靜態頁面不再同源。頁面執行在帶 `sandbox="allow-scripts"` 的框架中，並隨 HTML 傳送 `Content-Security-Policy: sandbox allow-scripts`，因此具有非透明來源，無法自行解除沙箱。`nginx-ui:token` 訊息已移除：頁面不再取得會話權杖，必須透過 `nginx-ui:http` 呼叫自己外掛的介面。頁面無法再存取主機的 `localStorage`、Cookie、DOM 和 REST API，沙箱也會阻擋表單、彈出視窗、下載和主機模態框。頁面以 `location.origin` 為目標來源向 `parent` 傳送訊息，只接受 `event.source` 為 `parent` 且 `event.origin` 為 `location.origin` 的訊息。頁面訊息到達時來源為 `null`，因此主機比較 `event.source`；主機回覆攜帶 Nginx UI 的來源。使用任何已移除能力的頁面需要針對首個包含此沙箱的版本進行遷移：將 `min_nginx_ui_version` 設為該版本，並提升外掛主版號。
:::

## 沙箱 {#sandbox}

靜態頁面執行在帶有 `sandbox="allow-scripts"` 的框架中，靜態路由也會隨 HTML 檔案傳送 `Content-Security-Policy: sandbox allow-scripts`。因此無論頁面嵌入 Nginx UI，還是直接開啟 HTML 檔案，它都擁有非透明來源（opaque origin）：

- 它無法讀取 Nginx UI 的儲存空間、Cookie 或 DOM；
- 它無法使用已登入的會話呼叫 Nginx UI 的 REST API；
- 它無法存取其他外掛，只能存取擁有該頁面的外掛自己的 HTTP 介面。

`allow-scripts` 讓指令碼可以執行；`allow-same-origin` 永遠不會被授予，因此頁面無法自行解除沙箱。唯一的出路是下面的訊息橋接。頁面顯示期間 Nginx UI 就會回覆佈景主題訊息；`nginx-ui:http` 呼叫還要求外掛已載入。

## 佈景主題 {#theme}

頁面向父視窗要求目前的佈景主題。頁面自身的來源是非透明的，但 Nginx UI 透過相對位址載入頁面，所以 `location.origin` 仍是 Nginx UI 的來源，頁面以它為目標來源：

```js
parent.postMessage({ type: 'nginx-ui:theme' }, location.origin)

window.addEventListener('message', (event) => {
  if (event.source !== parent || event.origin !== location.origin || event.data?.type !== 'nginx-ui:theme')
    return
  document.documentElement.dataset.theme = event.data.theme
})
```

回覆為 `{ type: 'nginx-ui:theme', theme }`，其中 `theme` 為 `light` 或 `dark`。佈景主題變化時，Nginx UI 也會主動傳送佈景主題訊息。不要假定回覆會立即到達，或只到達一次。頁面訊息到達時來源為 `null`，主機回覆攜帶 Nginx UI 的來源，因此頁面同時檢查 `event.source` 和 `event.origin`。不要以 `*` 為目標：直接嵌入該頁面檔案的網站會收到頁面送出的每則訊息，包括請求路徑和請求內容；只檢查 `event.source` 的頁面還會接受該網站偽造的回覆。

## 呼叫外掛 {#calling-the-plugin}

頁面透過 `nginx-ui:http` 訊息呼叫自己所屬外掛的 HTTP 介面。主機會加入身分驗證、節點和安全會話要求標頭並轉送要求，因此頁面自身從不持有認證。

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

### 要求

| 欄位 | 類型 | 意義 |
| --- | --- | --- |
| `type` | string | 必須正好是 `nginx-ui:http`。 |
| `id` | string 或 number | 關聯 ID，最多 64 個字元，會在回覆中原樣傳回。 |
| `method` | string | `GET`、`HEAD`、`POST`、`PUT`、`PATCH` 或 `DELETE`，必須大寫。 |
| `path` | string | 外掛 HTTP 介面下的路徑，規則見下文。 |
| `body` | 任意 JSON 值 | 選用的要求本文。 |

### 回覆

| 欄位 | 類型 | 意義 |
| --- | --- | --- |
| `type` | string | `nginx-ui:http`。 |
| `id` | string 或 number | 要求的 ID。 |
| `ok` | boolean | 介面以 2xx 狀態回應時為 `true`。 |
| `status` | number | 回應的 HTTP 狀態；未收到回應時為 `undefined`。 |
| `data` | JSON 或文字 | 介面的回應本文；`ok` 為 `false` 時為錯誤回應本文；沒有內容時為 `undefined`，主機拒絕離開外掛介面的重新導向時也是 `undefined`。 |
| `error` | string | 呼叫失敗的原因，`ok` 為 `false` 時存在。 |

外掛未載入、路徑被拒絕或要求失敗時，主機回覆 `ok: false`。請透過 `id` 關聯回覆：頁面可能同時有多個呼叫，外掛也可能以任意順序回應。

### 路徑與方法規則

- 路徑必須是字串，最多 2048 個字元；此上限也包含查詢字串。
- 路徑以正好一個 `/` 開頭，可以包含查詢字串。單獨的 `/` 指向外掛介面的根。路徑和查詢中都不允許原始 `#`；`%23` 可作為路徑資料使用。
- 路徑部分不能包含原始反斜線、原始控制字元或原始 `//`。這些規則只作用於路徑部分：查詢中可以攜帶 `//`、完整網址或反斜線作為資料，因此 `?url=http://example.com` 會被接受。
- 路徑和查詢中的每個 `%` 都必須起始一個合法的 `%HH` 轉義。
- 主機會校驗路徑的兩種形式：原始形式用於結構，百分號解碼後的形式用於語意。瀏覽器解析原始形式，而 nginx 與 Go 使用解碼後的形式。因此路徑部分在任何解碼層都不能包含百分號編碼的分隔符（`%2f`、`%2F`、`%5c`、`%5C`），包括雙重與三重編碼；也不能解碼出 `.` 或 `..` 片段，無論原始形式還是編碼形式（`%2e`、`%2e%2e`、`.%2e`、`%2e.`）。解碼後的位元組拼出字面文字 `2f` 或 `5c` 的轉義（例如 `%32%66`）也會被拒絕，因為再解碼一層就會變成分隔符。編碼的控制字元和非法 UTF-8（包括過長編碼）同樣會被拒絕。
- 查詢中的百分號編碼分隔符和點號可以作為資料，因為查詢不按路徑解析：`?next=%2Fsettings` 是合法的。
- 包含保留字元的片段應使用 `encodeURIComponent` 編碼，而不是自行拼寫轉義，例如 `/files/report%20(final).pdf` 和 `/search?q=a%2Fb`。
- 主機只在 `/api/plugins/<外掛 ID>/http/` 之下解析路徑，並拒絕離開此前綴的路徑。僅靠前綴檢查只是縱深防禦：URL 解析會保留轉義，因此真正拒絕編碼分隔符的是上面的解碼校驗。
- 只接受上面列出的方法，且必須大寫。
- 要求標頭由主機設定。頁面無法設定自訂要求標頭，要求本文和回應本文必須是 JSON 或文字，不支援二進位內容。

頁面無法存取其他外掛或 Nginx UI 的 REST API。被主機拒絕的呼叫不會轉送到任何地方。

外掛的 HTTP 介面只能重新導向到自己的 HTTP 介面前綴之內。如果 3xx 回應的 `Location` 離開 `/api/plugins/<外掛 ID>/http/`、是絕對位址或協定相對位址，Nginx UI 會拒絕它，因為瀏覽器會帶著主機的標頭跟隨該重新導向；頁面收到的是 `ok: false` 回覆。

## 從權杖訊息遷移 {#migration-from-the-token-message}

::: danger 破壞性變更：權杖訊息已移除
舊版本的橋接會用 `nginx-ui:token` 傳回已登入的會話權杖。該訊息已被移除：Nginx UI 只記錄一則警告，不再傳送任何內容。以前使用該權杖呼叫外掛 HTTP 介面的頁面，請改用 `nginx-ui:http`。以前用它呼叫 Nginx UI REST API 的頁面，需要改由外掛自己的 HTTP 介面提供所需資料。以前依賴主機儲存空間、Cookie、DOM 或同源框架的頁面，必須依上面的沙箱規則遷移。
:::

這是瀏覽器執行環境的變更，不是協定變更：`api_version` 仍為 `1`。請將 `min_nginx_ui_version` 設為首個包含此沙箱的版本，以便較舊的主機不會執行依賴此沙箱的頁面，並提升外掛主版號。首個強制執行此變更的版本在發佈時確定；不要假定更早的版本已經具備沙箱，即使它接受此清單。
