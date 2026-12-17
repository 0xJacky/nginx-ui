---
outline: [2, 3]
---

# 浏览器包

插件可以用 JavaScript 包向 Nginx UI 网页界面添加路由、面板、表单字段和列。浏览器包运行在 Nginx UI 页面内，使用页面自己的 Vue、Vue Router、Pinia 和 antdv-next，因此它的组件外观和行为与界面的其他部分一致。

只需要少量独立页面的插件可以改用[静态页面](./pages.md)，无需构建步骤。

## 声明浏览器包 {#declaring-the-bundle}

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

| 字段 | 含义 |
| --- | --- |
| `bundle_path` | 浏览器包，一个 JavaScript 文件。 |
| `style_path` | 它的样式表，一个 CSS 文件。 |
| `shared` | 构建浏览器包时所用共享库的版本范围。 |
| `chunks` | 浏览器包按需加载的附加文件。参见[分块](#chunks)。 |
| `pages` | [静态页面](./pages.md)。 |

## 构建 {#building}

[@nginxui/plugin-sdk](https://github.com/nginxui/plugin-sdk-web) 的 Vite 预设生成的浏览器包满足下面的所有规则，还会为你生成 `webapp` 块：

```ts
// webapp/vite.config.ts
import { defineNginxUiPluginConfig } from '@nginxui/plugin-sdk/vite'

export default defineNginxUiPluginConfig({ id: 'io.github.example.myplugin' })
```

`vite build` 会生成 `dist/main.js`、`dist/style.css` 和 `dist/manifest.webapp.json`，后者就是 `webapp` 块，其中的版本范围根据实际安装的版本计算。构建插件包时把它合并进 `plugin.json` 即可。

使用其他构建工具时，请遵守以下规则：

- **一个 IIFE 文件。** 入口是一个立即执行的脚本，不进行代码分割，也不使用 ES 模块导入。之后加载的代码以[分块](#chunks)的形式提供。
- **不包含共享库的副本。** 不要打包 Vue、Vue Router、Pinia、antdv-next、其图标库或 VueUse，也绝不要调用 `createApp`：响应式只在同一个 Vue 实例内有效。把它们标记为外部依赖，并映射到 `window.NginxUI.shared` 上的全局变量：

  | 包 | 全局变量 |
  | --- | --- |
  | `vue` | `window.NginxUI.shared.vue` |
  | `vue-router` | `window.NginxUI.shared.vueRouter` |
  | `pinia` | `window.NginxUI.shared.pinia` |
  | `antdv-next` | `window.NginxUI.shared.antdvNext` |
  | `@antdv-next/icons` | `window.NginxUI.shared.antdvIcons` |
  | `@vueuse/core` | `window.NginxUI.shared.vueuse` |

  绘制图表时，使用 Nginx UI 按需提供的 ECharts，而不是自己打包一份，参见[图表](#charts)。

- **一个纯 CSS 样式表。** 所有样式放在一个 CSS 文件中。编写纯 CSS（Nginx UI 的原子化 CSS 不可用），颜色使用 `--ant-*` 自定义属性，使暗色模式跟随 Nginx UI 的主题，并为每个选择器限定作用域：使用 Vue 的 `scoped` 样式，或者在类名前加上插件 ID。

## 注册插件 {#registering-the-plugin}

浏览器包在脚本执行期间用清单 ID 调用一次 `registerPlugin`：

```ts
import { defineNginxUIPlugin, registerPlugin } from '@nginxui/plugin-sdk'
import ChallengeForm from './ChallengeForm.vue'

registerPlugin('io.github.example.myplugin', defineNginxUIPlugin({
  setup(registry) {
    registry.registerSlot('certificate.challenge.form:dns01', ChallengeForm)
    registry.registerTranslations('zh_CN', { 'API token': 'API 令牌' })
  },
  teardown() {
    // stop timers and connections started outside components
  },
}))
```

没有调用 `registerPlugin`，或者用其他 ID 调用的浏览器包视为加载失败。无论如何，其他插件都会继续正常工作。

::: tip 提示
页面打开期间插件被禁用、卸载或更新时，Nginx UI 会在不刷新页面的情况下移除它的路由、插槽和设置面板，移除前先调用 `teardown()`。再次启用时，由于同一个脚本不能在一个页面中运行两次，Nginx UI 会对同一个定义再次调用 `setup`。因此 `setup` 可能运行多次，请在其中重置模块级状态。
:::

## Registry {#registry}

`setup(registry)` 收到的对象包含：

| 成员 | 用途 |
| --- | --- |
| `registerRoute(route, opts?)` | 在 Nginx UI 主布局下添加路由。`opts.parent` 把它嵌套到已有的侧边栏条目下，`opts.order` 控制排序。 |
| `registerSlot(slot, component, opts?)` | 把组件挂载到界面的扩展点。参见[插槽](./slots.md)。 |
| `registerTranslations(locale, messages)` | 向某种语言的翻译添加 `{ "<英文文本>": "<翻译>" }`。Nginx UI 界面自身的翻译优先，多个插件之间插件 ID 较小者生效。 |
| `registerSettingsPanel(component)` | 替换自动生成的设置表单。参见[设置面板](#settings-panel)。 |
| `http` | 访问插件自己的 [HTTP 接口](./http.md)的 HTTP 客户端，基础路径为 `./api/plugins/<插件 ID>/http`。返回完整的响应。 |
| `wsUrl(path)` | 连接到插件 HTTP 接口下 `path` 的 WebSocket 地址，包含 Nginx UI 接受连接所需的信息。可选。 |
| `loadChunk(name)` | 加载已声明的[分块](#chunks)。可选。 |
| `coreHttp` | Nginx UI REST API 的客户端，返回响应体。需要已批准的 `core_api` 权限：没有该权限时，除 `GET /dns_credentials` 兼容例外（见[宿主对话框](#host-dialogs)）外，每次调用都会被拒绝，参见[浏览器中的权限](./permissions.md#permissions-in-the-browser)。已弃用的 `window.NginxUI.shared.http` 已移除。这一检查只是让守规矩的浏览器包遵守自己的声明，并不是安全边界。静态页面则是隔离的：它们运行在沙箱框架中，并使用[页面桥接](./pages.md#calling-the-plugin)。 |
| `manifest` | 插件的清单。 |
| `host` | 只读的 `{ theme, locale, nodeId, username }`。 |

### 浏览器运行时的破坏性变更 {#browser-runtime-breaking-changes}

这些变更作用于浏览器包，而不是插件协议：`api_version` 仍为 `1`。它们属于首个包含这些变更的版本；请提升插件主版本号，并把 `min_nginx_ui_version` 设为该版本。

- 没有已批准 `core_api` 的插件，除 `GET /dns_credentials` 兼容例外外，`registry.coreHttp` 的每次调用都会被拒绝，且 `window.NginxUI.shared.http` 已移除。请声明 `core_api` 并使用 `registry.coreHttp`，参见[浏览器中的权限](./permissions.md#permissions-in-the-browser)。在更新中加入 `core_api` 后，插件会保持停止，直到操作员批准新权限。
- 静态页面不再与宿主同源：页面进入沙箱，`nginx-ui:token` 消息已移除，页面通过 `nginx-ui:http` 调用所属插件，参见[静态页面](./pages.md#calling-the-plugin)。页面以 `location.origin` 为目标，并检查 `event.source` 和 `event.origin`：页面消息到达时来源为 `null`，宿主回复携带 Nginx UI 的源。
- 宿主文档设置了 `frame-src 'self'`，因此插件页面无法把它的框架导向其他来源，浏览器包也无法嵌入跨源框架。

界面中的文字使用 Nginx UI 的 gettext：编写英文原文，并通过 `registerTranslations` 提供翻译。同样的翻译也用于[插槽](./slots.md)的标签、DNS-01 凭据表单和处理指示器。

Nginx UI 界面自身的翻译优先于插件翻译：Nginx UI 已经翻译的文字保留自己的译法。两个插件翻译同一段英文时，插件 ID 较小者生效，与加载顺序无关。插件翻译在切换语言后仍然保留；空译文会被忽略，改为显示英文原文。英文是源语言，其文字原样使用，因此只需为其他语言注册翻译，并以英文原文作为键。

### WebSocket {#websockets}

浏览器无法为 WebSocket 发送请求头，所以 Nginx UI 把所需信息放在地址中。请始终从 registry 获取这个地址：

```ts
const socket = registry.wsUrl ? new WebSocket(registry.wsUrl('/events')) : undefined
```

在通过 HTTPS 提供的页面上，这个地址使用 `wss:`，会连接到用户选择的节点，并带有 Nginx UI 在请求到达插件之前就会移除的凭据。绝不要自己拼接这样的地址。在没有 `wsUrl` 的版本上，请把实时更新视为不可用。

### 设置面板 {#settings-panel}

`registerSettingsPanel(component)` 用你自己的组件替换根据 `settings_schema` 生成的表单。组件会收到当前值 `settings`，以及 `save(settings)`，后者保存新值并把它们发给进程。

已存储的机密永远不会到达面板。Nginx UI 在响应浏览器之前，会把 `settings_schema` 中声明为 `secret` 的每个字段的值替换为占位内容 `__NGINX_UI_REDACTED__`，`settings` 中对应的就是这个值。既没有已存储的值、也没有 `default` 的机密保持为空或不出现。

只有这项声明才会把一个值标记为机密。即使面板替换了表单，也请在清单中保留 `settings_schema`：其他类型的字段会按存储的原样到达浏览器，没有 `settings_schema` 的插件的每个值也是如此。

`save(settings)` 根据收到的值处理 `secret` 字段：

| 值 | Nginx UI 存储的内容 |
| --- | --- |
| `__NGINX_UI_REDACTED__` | 它已存储的机密。没有已存储的机密时，什么也不存储。 |
| 省略该键 | 它已存储的值。任何类型的字段都是如此。 |
| `""` | 空字符串，也就是清除机密。 |
| 其他任何字符串 | 该字符串，作为新的机密。 |

如果保存后某个 `required` 字段没有值，保存会失败，并且不存储任何内容：它被发送为 `""` 或空列表，或者在没有已存储的值时被省略或以占位内容发送。`default` 不算作值。如果保存通过占位内容或省略键保留了已存储的机密，而该机密的 `bound_to` 列出的某个设置项被修改了，保存也会失败；Nginx UI 会显示一个指出该机密和设置项的错误，用户需要重新输入这个机密，参见[保存会保留哪些机密](./lifecycle.md#which-secrets-a-save-keeps)。Nginx UI 只存储 `settings_schema` 声明的键，其余的键会被丢弃。以上规则都不适用于没有 `settings_schema` 的插件：`save` 会原样存储收到的值，因此省略的键会被删除。保存之后，`settings` 重新变为已存储的值，机密照旧被替换，运行中的进程则通过 [`plugin.configure`](./lifecycle.md#settings) 收到真实的值。

`save` 在值存储后完成。保存失败时，它以一个 `Error` 拒绝，其 `message` 说明失败的原因。Nginx UI 已经在面板上方显示了这段文本（用户关闭了二次验证提示时除外），因此面板不需要再显示一遍。如果保存因机密绑定的设置项被修改而被拒绝，该错误的 `field` 会指出这个机密，面板可以据此请用户重新输入。即使面板没有其他要处理的，也请捕获这个拒绝，否则浏览器会把它记录为未处理的拒绝。在较旧的 Nginx UI 上，即使保存失败，`save` 也会完成。

因此，值为占位内容的字段应显示为已设置，绝不要把它当作可读的文本显示；除非用户输入了新的机密，否则把占位内容原样传回。占位内容只对 `save` 有意义，并且只在声明为 `secret` 的字段中有意义：其他类型的字段会把它当作文本存储。面板发往插件自己的 [HTTP 接口](./http.md)的请求，其请求体会被 Nginx UI 原样转发，因此插件在那里收到的占位内容只是一个普通字符串，参见[使用已存储的机密](./permissions.md#using-a-stored-secret)。

保存要通过与安装或启用插件相同的检查。已登录的账户启用了二次验证（一次性密码或 Passkey）时，保存需要安全会话：页面没有有效的安全会话时，Nginx UI 会要求完成二次验证，然后重新发送这次保存。没有启用二次验证的账户不会被要求验证，具有 `api:write` 范围的服务令牌以及向节点同步设置的集群控制端也不会。不要把已保存的值当作有人通过了二次验证的证明。公开演示拒绝一切保存。

清单声明了 `settings_schema.test` 时，组件还会收到 `test(settings)`。它请求进程[测试这些设置](./lifecycle.md#testing-settings)但不保存，并以 `{ ok, message, field? }` 完成。它从不拒绝：调用失败、测试被拒绝或插件出错，都会以 `ok: false` 完成。把 `settings` 中的机密保留为占位内容，即可用已存储的机密测试。如果测试因机密绑定的设置项被修改而被拒绝，`field` 会指出该机密，面板可以据此请用户重新输入。清单没有声明测试或 Nginx UI 版本较旧时，`test` 为 `undefined`，所以显示“测试”按钮前要先检查它：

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

不要自己添加用已存储机密做测试的 HTTP 接口，原因参见[测试设置](./lifecycle.md#testing-settings)。

### 宿主对话框 {#host-dialogs}

`window.NginxUI.shared.ui` 提供了浏览器包可以复用的 Nginx UI 对话框。`openDnsCredentialEditor()` 打开 DNS 凭据编辑器，返回新建的凭据，用户取消时返回 `undefined`。调用前请先检查该成员是否存在。

`listDnsCredentials()` 以 `{ id, name, code, provider?, provider_code? }` 的形式返回当前所选节点上保存的全部 DNS 凭据，读取列表失败时会被拒绝。它从不返回凭据的配置或密钥，也不需要任何权限，因此 DNS-01 表单无需 `core_api` 就能列出已保存的凭据。没有 `core_api` 的浏览器包如果仍调用 `registry.coreHttp.get('/dns_credentials')`，会通过这个兼容例外得到同一份列表；其他 `coreHttp` 调用仍会被拒绝。

## 分块 {#chunks}

较重的代码（例如带图表的仪表盘）可以放在分块中，由浏览器包在页面首次需要时加载。每个分块都是单独的 IIFE 文件，构建方式与入口相同，并在脚本执行时交出它的导出内容：

```js
window.NginxUI.registerChunk('io.github.example.myplugin', 'dashboard', { Dashboard })
```

入口按名称加载分块，例如作为异步路由组件：

```ts
registry.registerRoute({
  path: 'myplugin/dashboard',
  component: defineAsyncComponent(async () => {
    const { Dashboard } = await registry.loadChunk!('dashboard') as { Dashboard: Component }
    return Dashboard
  }),
})
```

- 每个分块都要在 `webapp.chunks` 中声明：名称匹配 `^[a-z0-9][a-z0-9_-]{0,31}$`，路径是包内的 `.js` 文件，且不能是入口文件，也不能与其他分块共用。`chunks` 需要同时声明 `bundle_path`。
- `loadChunk` 在每个页面中只加载一次每个分块，之后的调用得到相同的导出内容。未声明的名称、加载失败的文件，或者没有用插件 ID 和该名称调用 `registerChunk` 的脚本，都会使 Promise 被拒绝。
- 分块没有自己的样式表：把它的样式放进唯一的样式表，或者让分块自己添加一个限定作用域的 `<style>` 元素。

在较旧的 Nginx UI 版本中，`loadChunk` 可能不存在。浏览器包需要在这些版本上工作时，请先检测它是否存在。

## 图表 {#charts}

v3.2.0 及更高版本的 Nginx UI 会把自己的 [ECharts](https://echarts.apache.org) 和 [vue-echarts](https://github.com/ecomfe/vue-echarts) 提供给浏览器包。通过 `window.NginxUI.shared.loadEcharts()` 获取它们。第一次调用会下载这个库及下表中的所有图表类型，压缩后约 230 KB，与 Nginx UI 中带图表的页面加载的文件大体相同；每次调用都返回同一个对象：

| 成员 | 内容 |
| --- | --- |
| `core` | `echarts/core`：`use`、`init`、`registerMap`、`registerTheme`、`graphic` 以及其余核心 API。 |
| `charts` | `BarChart`、`GaugeChart`、`LineChart`、`MapChart`、`PieChart` |
| `components` | `GridComponent`、`LegendComponent`、`TitleComponent`、`TooltipComponent`、`VisualMapComponent` |
| `renderers` | `CanvasRenderer` |
| `vueEcharts` | `vue-echarts`，其 `default` 导出就是 `VChart` 组件。 |

这些是 Nginx UI 自己绘图用到的图表和组件；另外还共享 `PieChart`，供插件绘制饼图或环形图。共享更多内容会让 Nginx UI 的每个图表页面也多加载一些，因此以后的版本可能调整这个列表：传给 `core.use` 之前先检查成员是否存在。需要其他图表类型或组件的浏览器包不能把它们加到共享的 `core` 上，那样会带来另一份 ECharts 内部实现。这样的浏览器包应改为自带一份完整的 ECharts，从 `echarts` 导入；如果用到 `vue-echarts`，也要一并自带，因为 `VChart` 使用构建时引用的 `echarts/core` 绘图。它不映射任何内容到 `window.NginxUI.shared.echarts`，也绝不混用两者。

`loadEcharts` 只提供给运行在 Nginx UI 页面中的浏览器包及其分块。[静态页面](./pages.md#sandbox)运行在来源不透明的沙箱框架中，无法访问 `window.NginxUI`，因此需要绘制图表的页面要随页面自带图表库。

```ts
import { defineAsyncComponent, h } from 'vue'

// 在 setup(registry) 中。ECharts 在图表第一次渲染时加载，
// 而不是随浏览器包一起加载。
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

ECharts 的 `dark` 主题会绘制自己的背景，因此把 `backgroundColor` 设为 `transparent`，让图表下方的卡片保持可见。

这个示例没有从 ECharts 导入任何内容，所以适用于任何构建方式，也不需要给 [@nginxui/plugin-sdk](https://github.com/nginxui/plugin-sdk-web) 预设传任何选项。[分块](#chunks)也可以像导入其他模块一样导入 `echarts/core`、`echarts/charts`、`echarts/components`、`echarts/renderers` 和 `vue-echarts`，只要把它们映射到 `window.NginxUI.shared.echarts.core`、`.charts`、`.components`、`.renderers` 和 `.vueEcharts`。这个对象在 `loadEcharts()` 完成之后才存在，所以要在它之后加载这样的分块：

```ts
await window.NginxUI.shared.loadEcharts!()
const { Dashboard } = await registry.loadChunk!('dashboard') as { Dashboard: Component }
```

从 @nginxui/plugin-sdk 0.1.3 起，预设会完成这项映射：给 `nginxUiChunkPlugin` 和 `nginxUiPlugin` 都传入 `sharedEcharts: true`。前者映射分块中的导入，后者在 `webapp.shared` 中声明 `echarts` 和 `vue-echarts` 的版本范围。如果浏览器包在较旧的 Nginx UI 上没有图表也要继续工作（见下文），就只给 `nginxUiChunkPlugin` 传这个选项，并在加载分块之前检查 `loadEcharts` 是否存在。

手动映射时要注意 `vue-echarts` 的默认导入，否则它拿到的是整个对象而不是 `VChart`。Rollup（Vite 7 及更早版本）只有在 `output.interop` 设为 `'auto'` 时才能正确读取。Rolldown（Vite 8）没有这个选项，而且当插件的 `package.json` 含有 `"type": "module"` 时，会忽略 Nginx UI 设置的 `__esModule` 标记。这时不要把 `vue-echarts` 映射到全局变量，而是映射到自己写的一个小模块：它把 `window.NginxUI.shared.echarts.vueEcharts.default` 导出为 `default`，并显式导出用到的具名导出，例如 `THEME_KEY`。

在 `webapp.shared` 中声明版本，例如 `"echarts": ">=6.1.0 <7", "vue-echarts": ">=8.3.2 <9"`。较旧的 Nginx UI 两者都不共享，会因此跳过这个浏览器包，而不是在打开页面时出错。如果浏览器包在那里没有图表也能继续工作，就不要把两者写进 `webapp.shared`，改为检查 `loadEcharts` 是否存在。

ECharts 在整个页面中只有一份注册表，浏览器包注册的内容会影响 Nginx UI 和其他所有插件。`core.use` 只会添加，可以重复调用。注册的每个地图、主题和语言都要以插件 ID 作为名称前缀，例如 `io.github.example.myplugin.world`，也绝不要注册不是你创建的名称：Nginx UI 自己会注册 `world`、`china` 等地图，ECharts 自带 `default` 和 `dark` 主题以及各语言。不要调用 `setPlatformAPI`，也不要调用作用于所有图表的钩子：`registerPreprocessor`、`registerPostInit`、`registerPostUpdate`、`registerUpdateLifecycle`、`registerLoading`、`registerAction` 和 `registerTransform`。

## 共享库版本 {#shared-library-versions}

加载浏览器包之前，Nginx UI 会用自己运行的版本（`window.NginxUI.shared.versions`）检查 `webapp.shared` 中的每个版本范围。如果浏览器包声明了 Nginx UI 不共享的库，或者当前版本不满足声明的范围，它就会被跳过，并在浏览器控制台中给出警告，界面的其余部分继续正常工作。请在浏览器包允许的前提下尽量放宽版本范围。

共享的库有 `vue`、`vue-router`、`pinia`、`antdv-next` 和 `@vueuse/core`，v3.2.0 及更高版本的 Nginx UI 还共享 `echarts` 和 `vue-echarts`。

## 开发 {#developing}

无需打包即可从本地开发服务器加载浏览器包，参见[开发与调试](./development.md#developing-a-browser-bundle)。
