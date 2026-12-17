---
outline: [2, 3]
---

# 瀏覽器套件

外掛可以用 JavaScript 套件向 Nginx UI 網頁介面加入路由、面板、表單欄位和欄。瀏覽器套件在 Nginx UI 頁面內執行，使用頁面自己的 Vue、Vue Router、Pinia 和 antdv-next，因此它的元件外觀和行為與介面的其他部分一致。

只需要少量獨立頁面的外掛可以改用[靜態頁面](./pages.md)，不需建置步驟。

## 宣告瀏覽器套件 {#declaring-the-bundle}

```json [plugin.json]
"webapp": {
  "bundle_path": "webapp/dist/main.js",
  "style_path": "webapp/dist/style.css",
  "shared": {
    "vue": ">=3.5.42 <4",
    "antdv-next": ">=1.5.4 <2"
  },
  "chunks": {
    "dashboard": "webapp/dist/chunks/dashboard.js"
  }
}
```

| 欄位 | 意義 |
| --- | --- |
| `bundle_path` | 瀏覽器套件，一個 JavaScript 檔案。 |
| `style_path` | 它的樣式表，一個 CSS 檔案。 |
| `shared` | 建置瀏覽器套件時所用共用函式庫的版本範圍。 |
| `chunks` | 瀏覽器套件依需要載入的附加檔案。參見[分塊](#chunks)。 |
| `pages` | [靜態頁面](./pages.md)。 |

## 建置 {#building}

[@nginxui/plugin-sdk](https://github.com/nginxui/plugin-sdk-web) 的 Vite 預設設定產生的瀏覽器套件符合下列所有規則，還會為你產生 `webapp` 區塊：

```ts
// webapp/vite.config.ts
import { defineNginxUiPluginConfig } from '@nginxui/plugin-sdk/vite'

export default defineNginxUiPluginConfig({ id: 'io.github.example.myplugin' })
```

`vite build` 會產生 `dist/main.js`、`dist/style.css` 和 `dist/manifest.webapp.json`，後者就是 `webapp` 區塊，其中的版本範圍根據實際安裝的版本計算。建置外掛套件時把它合併進 `plugin.json` 即可。

使用其他建置工具時，請遵守以下規則：

- **一個 IIFE 檔案。** 入口是一個立即執行的指令碼，不進行程式碼分割，也不使用 ES 模組匯入。之後載入的程式碼以[分塊](#chunks)的形式提供。
- **不包含共用函式庫的副本。** 不要打包 Vue、Vue Router、Pinia、antdv-next、其圖示庫或 VueUse，也絕不要呼叫 `createApp`：響應式只在同一個 Vue 實例內有效。把它們標記為外部相依，並對應到 `window.NginxUI.shared` 上的全域變數：

  | 套件 | 全域變數 |
  | --- | --- |
  | `vue` | `window.NginxUI.shared.vue` |
  | `vue-router` | `window.NginxUI.shared.vueRouter` |
  | `pinia` | `window.NginxUI.shared.pinia` |
  | `antdv-next` | `window.NginxUI.shared.antdvNext` |
  | `@antdv-next/icons` | `window.NginxUI.shared.antdvIcons` |
  | `@vueuse/core` | `window.NginxUI.shared.vueuse` |

  繪製圖表時，使用 Nginx UI 依需求提供的 ECharts，而不是自己打包一份，參見[圖表](#charts)。

- **一個純 CSS 樣式表。** 所有樣式放在一個 CSS 檔案中。撰寫純 CSS（Nginx UI 的原子化 CSS 無法使用），顏色使用 `--ant-*` 自訂屬性，使深色模式跟隨 Nginx UI 的佈景主題，並為每個選擇器限定範圍：使用 Vue 的 `scoped` 樣式，或者在類別名稱前加上外掛 ID。

## 註冊外掛 {#registering-the-plugin}

瀏覽器套件在指令碼執行期間用清單 ID 呼叫一次 `registerPlugin`：

```ts
import { defineNginxUIPlugin, registerPlugin } from '@nginxui/plugin-sdk'
import ChallengeForm from './ChallengeForm.vue'

registerPlugin('io.github.example.myplugin', defineNginxUIPlugin({
  setup(registry) {
    registry.registerSlot('certificate.challenge.form:dns01', ChallengeForm)
    registry.registerTranslations('zh_TW', { 'API token': 'API 權杖' })
  },
  teardown() {
    // stop timers and connections started outside components
  },
}))
```

沒有呼叫 `registerPlugin`，或者用其他 ID 呼叫的瀏覽器套件視為載入失敗。無論如何，其他外掛都會繼續正常運作。

::: tip 提示
頁面開啟期間外掛被停用、解除安裝或更新時，Nginx UI 會在不重新整理頁面的情況下移除它的路由、插槽和設定面板，移除前先呼叫 `teardown()`。再次啟用時，由於同一個指令碼不能在一個頁面中執行兩次，Nginx UI 會對同一個定義再次呼叫 `setup`。因此 `setup` 可能執行多次，請在其中重設模組層級的狀態。
:::

## Registry {#registry}

`setup(registry)` 收到的物件包含：

| 成員 | 用途 |
| --- | --- |
| `registerRoute(route, opts?)` | 在 Nginx UI 主版面下加入路由。`opts.parent` 把它巢狀到已有的側邊欄項目下，`opts.order` 控制排序。 |
| `registerSlot(slot, component, opts?)` | 把元件掛載到介面的擴充點。參見[插槽](./slots.md)。 |
| `registerTranslations(locale, messages)` | 向某種語言的翻譯加入 `{ "<英文文字>": "<翻譯>" }`。Nginx UI 介面本身的翻譯優先，多個外掛之間外掛 ID 較小者生效。 |
| `registerSettingsPanel(component)` | 取代自動產生的設定表單。參見[設定面板](#settings-panel)。 |
| `http` | 存取外掛自己的 [HTTP 介面](./http.md)的 HTTP 用戶端，基礎路徑為 `./api/plugins/<外掛 ID>/http`。回傳完整的回應。 |
| `wsUrl(path)` | 連線到外掛 HTTP 介面下 `path` 的 WebSocket 網址，包含 Nginx UI 接受連線所需的資訊。選用。 |
| `loadChunk(name)` | 載入已宣告的[分塊](#chunks)。選用。 |
| `coreHttp` | Nginx UI REST API 的用戶端，回傳回應本文。需要已核准的 `core_api` 權限：沒有該權限時，除 `GET /dns_credentials` 相容例外（見[主機對話框](#host-dialogs)）外，每次呼叫都會被拒絕，參見[瀏覽器中的權限](./permissions.md#permissions-in-the-browser)。已棄用的 `window.NginxUI.shared.http` 已移除。這項檢查只是讓守規矩的瀏覽器套件遵守自己的宣告，並不是安全邊界。靜態頁面則是隔離的：它們執行在沙箱框架中，並使用[頁面橋接](./pages.md#calling-the-plugin)。 |
| `manifest` | 外掛的清單。 |
| `host` | 唯讀的 `{ theme, locale, nodeId, username }`。 |

### 瀏覽器執行環境的破壞性變更 {#browser-runtime-breaking-changes}

這些變更作用於瀏覽器套件，而不是外掛協定：`api_version` 仍為 `1`。它們屬於首個包含這些變更的版本；請提升外掛主版號，並將 `min_nginx_ui_version` 設為該版本。

- 沒有已核准 `core_api` 的外掛，除 `GET /dns_credentials` 相容例外外，`registry.coreHttp` 的每次呼叫都會被拒絕，且 `window.NginxUI.shared.http` 已移除。請宣告 `core_api` 並使用 `registry.coreHttp`，參見[瀏覽器中的權限](./permissions.md#permissions-in-the-browser)。在更新中加入 `core_api` 後，外掛會維持停止，直到操作員核准新權限。
- 靜態頁面不再與主機同源：頁面進入沙箱，`nginx-ui:token` 訊息已移除，頁面透過 `nginx-ui:http` 呼叫所屬外掛，參見[靜態頁面](./pages.md#calling-the-plugin)。頁面以 `location.origin` 為目標，並檢查 `event.source` 和 `event.origin`：頁面訊息到達時來源為 `null`，主機回覆攜帶 Nginx UI 的來源。
- 主機文件設定了 `frame-src 'self'`，因此外掛頁面無法把它的框架導向其他來源，瀏覽器套件也無法嵌入跨來源框架。

介面中的文字使用 Nginx UI 的 gettext：撰寫英文原文，並透過 `registerTranslations` 提供翻譯。同樣的翻譯也用於[插槽](./slots.md)的標籤、DNS-01 認證表單和處理指示器。

Nginx UI 介面本身的翻譯優先於外掛翻譯：Nginx UI 已經翻譯的文字保留自己的譯法。兩個外掛翻譯同一段英文時，外掛 ID 較小者生效，與載入順序無關。外掛翻譯在切換語言後仍然保留；空譯文會被忽略，改為顯示英文原文。英文是來源語言，其文字原樣使用，因此只需為其他語言註冊翻譯，並以英文原文作為鍵。

### WebSocket {#websockets}

瀏覽器無法為 WebSocket 傳送請求標頭，所以 Nginx UI 把所需資訊放在網址中。請一律從 registry 取得這個網址：

```ts
const socket = registry.wsUrl ? new WebSocket(registry.wsUrl('/events')) : undefined
```

在透過 HTTPS 提供的頁面上，這個網址使用 `wss:`，會連線到使用者選擇的節點，並帶有 Nginx UI 在請求到達外掛之前就會移除的認證。絕不要自己組合這樣的網址。在沒有 `wsUrl` 的版本上，請把即時更新視為無法使用。

### 設定面板 {#settings-panel}

`registerSettingsPanel(component)` 用你自己的元件取代根據 `settings_schema` 產生的表單。元件會收到目前值 `settings`，以及 `save(settings)`，後者儲存新值並把它們傳給進程。

已儲存的機密永遠不會到達面板。Nginx UI 在回應瀏覽器之前，會把 `settings_schema` 中宣告為 `secret` 的每個欄位的值取代為預留位置內容 `__NGINX_UI_REDACTED__`，`settings` 中對應的就是這個值。既沒有已儲存的值、也沒有 `default` 的機密保持為空或不出現。

只有這項宣告才會把一個值標記為機密。即使面板取代了表單，也請在清單中保留 `settings_schema`：其他型別的欄位會按儲存的原樣到達瀏覽器，沒有 `settings_schema` 的外掛的每個值也是如此。

`save(settings)` 根據收到的值處理 `secret` 欄位：

| 值 | Nginx UI 儲存的內容 |
| --- | --- |
| `__NGINX_UI_REDACTED__` | 它已儲存的機密。沒有已儲存的機密時，什麼也不儲存。 |
| 省略該鍵 | 它已儲存的值。任何型別的欄位都是如此。 |
| `""` | 空字串，也就是清除機密。 |
| 其他任何字串 | 該字串，作為新的機密。 |

如果儲存後某個 `required` 欄位沒有值，儲存會失敗，並且不儲存任何內容：它被傳送為 `""` 或空清單，或者在沒有已儲存的值時被省略或以預留位置內容傳送。`default` 不算作值。如果儲存透過預留位置內容或省略鍵保留了已儲存的機密，而該機密的 `bound_to` 列出的某個設定項被修改了，儲存也會失敗；Nginx UI 會顯示一個指出該機密和設定項的錯誤，使用者需要重新輸入這個機密，參見[儲存會保留哪些機密](./lifecycle.md#which-secrets-a-save-keeps)。Nginx UI 只儲存 `settings_schema` 宣告的鍵，其餘的鍵會被捨棄。以上規則都不適用於沒有 `settings_schema` 的外掛：`save` 會原樣儲存收到的值，因此省略的鍵會被刪除。儲存之後，`settings` 重新變為已儲存的值，機密照舊被取代，執行中的進程則透過 [`plugin.configure`](./lifecycle.md#settings) 收到真實的值。

`save` 在值儲存後完成。儲存失敗時，它以一個 `Error` 拒絕，其 `message` 說明失敗的原因。Nginx UI 已經在面板上方顯示了這段文字（使用者關閉了雙因素驗證提示時除外），因此面板不需要再顯示一遍。如果儲存因機密綁定的設定項被修改而被拒絕，該錯誤的 `field` 會指出這個機密，面板可以據此請使用者重新輸入。即使面板沒有其他要處理的，也請捕捉這個拒絕，否則瀏覽器會把它記錄為未處理的拒絕。在較舊的 Nginx UI 上，即使儲存失敗，`save` 也會完成。

因此，值為預留位置內容的欄位應顯示為已設定，絕不要把它當作可讀的文字顯示；除非使用者輸入了新的機密，否則把預留位置內容原樣傳回。預留位置內容只對 `save` 有意義，並且只在宣告為 `secret` 的欄位中有意義：其他型別的欄位會把它當作文字儲存。面板發往外掛自己的 [HTTP 介面](./http.md)的請求，其請求本文會被 Nginx UI 原樣轉發，因此外掛在那裡收到的預留位置內容只是一個普通字串，參見[使用已儲存的機密](./permissions.md#using-a-stored-secret)。

儲存要通過與安裝或啟用外掛相同的檢查。已登入的帳號啟用了雙因素驗證（一次性密碼或 Passkey）時，儲存需要安全工作階段：頁面沒有有效的安全工作階段時，Nginx UI 會要求完成雙因素驗證，然後重新傳送這次儲存。沒有啟用雙因素驗證的帳號不會被要求驗證，具有 `api:write` 範圍的服務權杖以及向節點同步設定的叢集控制端也不會。不要把已儲存的值當作有人通過了雙因素驗證的證明。公開展示拒絕一切儲存。

清單宣告了 `settings_schema.test` 時，元件還會收到 `test(settings)`。它請求進程[測試這些設定](./lifecycle.md#testing-settings)但不儲存，並以 `{ ok, message, field? }` 完成。它從不拒絕：呼叫失敗、測試被拒絕或外掛出錯，都會以 `ok: false` 完成。把 `settings` 中的機密保留為預留位置內容，即可用已儲存的機密測試。如果測試因機密綁定的設定項被修改而被拒絕，`field` 會指出該機密，面板可以據此請使用者重新輸入。清單沒有宣告測試或 Nginx UI 版本較舊時，`test` 為 `undefined`，所以顯示「測試」按鈕前要先檢查它：

```vue
<script setup lang="ts">
import type { SettingsPanelProps } from '@nginxui/plugin-sdk'
import { ref } from 'vue'

const props = defineProps<SettingsPanelProps>()
const result = ref<string>()

async function runTest() {
  const outcome = await props.test!({ ...props.settings })
  result.value = outcome.ok ? 'Connected' : outcome.message
}
</script>

<template>
  <button v-if="props.test" @click="runTest">Test</button>
  <p v-if="result">{{ result }}</p>
</template>
```

不要自己新增用已儲存機密做測試的 HTTP 介面，原因參見[測試設定](./lifecycle.md#testing-settings)。

### 宿主對話框 {#host-dialogs}

`window.NginxUI.shared.ui` 提供了瀏覽器套件可以重複使用的 Nginx UI 對話框。`openDnsCredentialEditor()` 開啟 DNS 認證編輯器，回傳新建的認證，使用者取消時回傳 `undefined`。呼叫前請先檢查該成員是否存在。

`listDnsCredentials()` 以 `{ id, name, code, provider?, provider_code? }` 的形式回傳目前所選節點上儲存的全部 DNS 認證，讀取清單失敗時會被拒絕。它從不回傳認證的設定或金鑰，也不需要任何權限，因此 DNS-01 表單不需要 `core_api` 就能列出已儲存的認證。沒有 `core_api` 的瀏覽器套件如果仍呼叫 `registry.coreHttp.get('/dns_credentials')`，會透過這個相容例外取得同一份清單；其他 `coreHttp` 呼叫仍會被拒絕。

## 分塊 {#chunks}

較重的程式碼（例如帶圖表的儀表板）可以放在分塊中，由瀏覽器套件在頁面首次需要時載入。每個分塊都是單獨的 IIFE 檔案，建置方式與入口相同，並在指令碼執行時交出它的匯出內容：

```js
window.NginxUI.registerChunk('io.github.example.myplugin', 'dashboard', { Dashboard })
```

入口依名稱載入分塊，例如作為非同步路由元件：

```ts
registry.registerRoute({
  path: 'myplugin/dashboard',
  component: defineAsyncComponent(async () => {
    const { Dashboard } = await registry.loadChunk!('dashboard') as { Dashboard: Component }
    return Dashboard
  }),
})
```

- 每個分塊都要在 `webapp.chunks` 中宣告：名稱符合 `^[a-z0-9][a-z0-9_-]{0,31}$`，路徑是套件內的 `.js` 檔案，且不能是入口檔案，也不能與其他分塊共用。`chunks` 需要同時宣告 `bundle_path`。
- `loadChunk` 在每個頁面中只載入一次每個分塊，之後的呼叫得到相同的匯出內容。未宣告的名稱、載入失敗的檔案，或者沒有用外掛 ID 和該名稱呼叫 `registerChunk` 的指令碼，都會使 Promise 被拒絕。
- 分塊沒有自己的樣式表：把它的樣式放進唯一的樣式表，或者讓分塊自己加入一個限定範圍的 `<style>` 元素。

在較舊的 Nginx UI 版本中，`loadChunk` 可能不存在。瀏覽器套件需要在這些版本上運作時，請先偵測它是否存在。

## 圖表 {#charts}

v3.2.0 及更新版本的 Nginx UI 會把自己的 [ECharts](https://echarts.apache.org) 和 [vue-echarts](https://github.com/ecomfe/vue-echarts) 提供給瀏覽器套件。透過 `window.NginxUI.shared.loadEcharts()` 取得它們。第一次呼叫會下載這個函式庫及下表中的所有圖表類型，壓縮後約 230 KB，與 Nginx UI 中帶圖表的頁面載入的檔案大致相同；每次呼叫都回傳同一個物件：

| 成員 | 內容 |
| --- | --- |
| `core` | `echarts/core`：`use`、`init`、`registerMap`、`registerTheme`、`graphic` 以及其餘核心 API。 |
| `charts` | `BarChart`、`GaugeChart`、`LineChart`、`MapChart`、`PieChart` |
| `components` | `GridComponent`、`LegendComponent`、`TitleComponent`、`TooltipComponent`、`VisualMapComponent` |
| `renderers` | `CanvasRenderer` |
| `vueEcharts` | `vue-echarts`，其 `default` 匯出就是 `VChart` 元件。 |

這些是 Nginx UI 自己繪圖用到的圖表和元件；另外還共用 `PieChart`，供外掛繪製圓餅圖或環形圖。共用更多內容會讓 Nginx UI 的每個圖表頁面也多載入一些，因此之後的版本可能調整這份清單：傳給 `core.use` 之前先檢查成員是否存在。需要其他圖表類型或元件的瀏覽器套件不能把它們加到共用的 `core` 上，那樣會帶來另一份 ECharts 內部實作。這樣的瀏覽器套件應改為自帶一份完整的 ECharts，從 `echarts` 匯入；如果用到 `vue-echarts`，也要一併自帶，因為 `VChart` 使用建置時參照的 `echarts/core` 繪圖。它不對應任何內容到 `window.NginxUI.shared.echarts`，也絕不混用兩者。

`loadEcharts` 只提供給執行在 Nginx UI 頁面中的瀏覽器套件及其分塊。[靜態頁面](./pages.md#sandbox)執行在來源不透明的沙箱框架中，無法存取 `window.NginxUI`，因此需要繪製圖表的頁面要隨頁面自帶圖表函式庫。

```ts
import { defineAsyncComponent, h } from 'vue'

// 在 setup(registry) 中。ECharts 在圖表第一次算繪時載入，
// 而不是隨瀏覽器套件一起載入。
const TrafficChart = defineAsyncComponent(async () => {
  const { core, charts, components, renderers, vueEcharts } = await window.NginxUI.shared.loadEcharts!()
  core.use([charts.LineChart, components.GridComponent, components.TooltipComponent, renderers.CanvasRenderer])

  return (props: { option: Record<string, unknown> }) => h(vueEcharts.default, {
    option: { backgroundColor: 'transparent', ...props.option },
    theme: registry.host.theme === 'dark' ? 'dark' : undefined,
    autoresize: true,
    style: { height: '320px' },
  })
})
```

ECharts 的 `dark` 佈景主題會繪製自己的背景，因此把 `backgroundColor` 設為 `transparent`，讓圖表下方的卡片保持可見。

這個範例沒有從 ECharts 匯入任何內容，所以適用於任何建置方式，也不需要給 [@nginxui/plugin-sdk](https://github.com/nginxui/plugin-sdk-web) 預設傳任何選項。[分塊](#chunks)也可以像匯入其他模組一樣匯入 `echarts/core`、`echarts/charts`、`echarts/components`、`echarts/renderers` 和 `vue-echarts`，只要把它們對應到 `window.NginxUI.shared.echarts.core`、`.charts`、`.components`、`.renderers` 和 `.vueEcharts`。這個物件在 `loadEcharts()` 完成之後才存在，所以要在它之後載入這樣的分塊：

```ts
await window.NginxUI.shared.loadEcharts!()
const { Dashboard } = await registry.loadChunk!('dashboard') as { Dashboard: Component }
```

從 @nginxui/plugin-sdk 0.1.3 起，預設會完成這項對應：給 `nginxUiChunkPlugin` 和 `nginxUiPlugin` 都傳入 `sharedEcharts: true`。前者對應分塊中的匯入，後者在 `webapp.shared` 中宣告 `echarts` 和 `vue-echarts` 的版本範圍。如果瀏覽器套件在較舊的 Nginx UI 上沒有圖表也要繼續運作（見下文），就只給 `nginxUiChunkPlugin` 傳這個選項，並在載入分塊之前檢查 `loadEcharts` 是否存在。

手動對應時要注意 `vue-echarts` 的預設匯入，否則它拿到的是整個物件而不是 `VChart`。Rollup（Vite 7 及更早版本）只有在 `output.interop` 設為 `'auto'` 時才能正確讀取。Rolldown（Vite 8）沒有這個選項，而且當外掛的 `package.json` 含有 `"type": "module"` 時，會忽略 Nginx UI 設定的 `__esModule` 標記。這時不要把 `vue-echarts` 對應到全域變數，而是對應到自己寫的一個小模組：它把 `window.NginxUI.shared.echarts.vueEcharts.default` 匯出為 `default`，並明確匯出用到的具名匯出，例如 `THEME_KEY`。

在 `webapp.shared` 中宣告版本，例如 `"echarts": ">=6.1.0 <7", "vue-echarts": ">=8.3.2 <9"`。較舊的 Nginx UI 兩者都不共用，會因此略過這個瀏覽器套件，而不是在開啟頁面時出錯。如果瀏覽器套件在那裡沒有圖表也能繼續運作，就不要把兩者寫進 `webapp.shared`，改為檢查 `loadEcharts` 是否存在。

ECharts 在整個頁面中只有一份註冊表，瀏覽器套件註冊的內容會影響 Nginx UI 和其他所有外掛。`core.use` 只會新增，可以重複呼叫。註冊的每個地圖、佈景主題和語系都要以外掛 ID 作為名稱前綴，例如 `io.github.example.myplugin.world`，也絕不要註冊不是你建立的名稱：Nginx UI 自己會註冊 `world`、`china` 等地圖，ECharts 內建 `default` 和 `dark` 佈景主題以及各語系。不要呼叫 `setPlatformAPI`，也不要呼叫作用於所有圖表的掛鉤：`registerPreprocessor`、`registerPostInit`、`registerPostUpdate`、`registerUpdateLifecycle`、`registerLoading`、`registerAction` 和 `registerTransform`。

## 共用函式庫版本 {#shared-library-versions}

載入瀏覽器套件之前，Nginx UI 會用自己執行的版本（`window.NginxUI.shared.versions`）檢查 `webapp.shared` 中的每個版本範圍。如果瀏覽器套件宣告了 Nginx UI 不共用的函式庫，或者目前版本不符合宣告的範圍，它就會被略過，並在瀏覽器主控台中給出警告，介面的其餘部分繼續正常運作。請在瀏覽器套件允許的前提下盡量放寬版本範圍。

共用的函式庫有 `vue`、`vue-router`、`pinia`、`antdv-next` 和 `@vueuse/core`，v3.2.0 及更新版本的 Nginx UI 還共用 `echarts` 和 `vue-echarts`。

## 開發 {#developing}

不需打包即可從本機開發伺服器載入瀏覽器套件，參見[開發與除錯](./development.md#developing-a-browser-bundle)。
