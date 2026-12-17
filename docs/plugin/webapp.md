---
outline: [2, 3]
---

# Browser Bundle

A plugin can add routes, panels, form fields and columns to the Nginx UI web
interface with a JavaScript bundle. The bundle runs inside the Nginx UI page
and uses the page's own Vue, Vue Router, Pinia and antdv-next, so its
components look and behave like the rest of the interface.

A plugin that only needs a few pages of its own can use
[static pages](./pages.md) instead, which need no build step.

## Declaring the Bundle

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

| Field | Meaning |
| --- | --- |
| `bundle_path` | The bundle, one JavaScript file. |
| `style_path` | Its stylesheet, one CSS file. |
| `shared` | The version ranges of the shared libraries the bundle was built against. |
| `chunks` | Extra files the bundle loads on demand. See [Chunks](#chunks). |
| `pages` | [Static pages](./pages.md). |

## Building

The [@nginxui/plugin-sdk](https://github.com/nginxui/plugin-sdk-web) Vite
preset produces a bundle that follows every rule below and writes the
`webapp` block for you:

```ts
// webapp/vite.config.ts
import { defineNginxUiPluginConfig } from '@nginxui/plugin-sdk/vite'

export default defineNginxUiPluginConfig({ id: 'io.github.example.myplugin' })
```

`vite build` then writes `dist/main.js`, `dist/style.css` and
`dist/manifest.webapp.json`, the `webapp` block with version ranges computed
from what is actually installed. Merge it into `plugin.json` when you build
the package.

With another build tool, follow these rules:

- **One IIFE file.** The entry is a single immediately invoked script, with
  no code splitting and no ES module imports. Code loaded later comes as
  [chunks](#chunks).
- **No copy of the shared libraries.** Do not bundle Vue, Vue Router, Pinia,
  antdv-next, its icons or VueUse, and never call `createApp`: reactivity
  only works within one Vue instance. Mark them external and map them to the
  globals on `window.NginxUI.shared`:

  | Package | Global |
  | --- | --- |
  | `vue` | `window.NginxUI.shared.vue` |
  | `vue-router` | `window.NginxUI.shared.vueRouter` |
  | `pinia` | `window.NginxUI.shared.pinia` |
  | `antdv-next` | `window.NginxUI.shared.antdvNext` |
  | `@antdv-next/icons` | `window.NginxUI.shared.antdvIcons` |
  | `@vueuse/core` | `window.NginxUI.shared.vueuse` |

  For charts, use the ECharts that Nginx UI lends on demand instead of
  bundling one, see [Charts](#charts).

- **One plain stylesheet.** Ship all styles in one CSS file. Write plain CSS
  (the utility CSS of Nginx UI is not available), use the `--ant-*` custom
  properties for colors so dark mode follows the Nginx UI theme, and scope
  every selector, with Vue `scoped` styles or class names prefixed by the
  plugin id.

## Registering the Plugin

While its script runs, the bundle calls `registerPlugin` once, with its
manifest id:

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

A bundle that does not call `registerPlugin`, or calls it with another id,
counts as failed to load. Other plugins keep working either way.

::: tip
When a plugin is disabled, uninstalled or updated while the page is open,
Nginx UI removes its routes, slots and settings panel without a reload,
calling `teardown()` first. When it is enabled again, Nginx UI calls `setup`
again on the same definition, since a script cannot run twice on one page.
Expect `setup` to run more than once and reset any module level state in it.
:::

## Registry

`setup(registry)` receives:

| Member | Purpose |
| --- | --- |
| `registerRoute(route, opts?)` | Adds a route under the main layout of Nginx UI. `opts.parent` nests it under an existing sidebar entry, `opts.order` sorts it there. |
| `registerSlot(slot, component, opts?)` | Mounts a component into an extension point of the interface. See [Slots](./slots.md). |
| `registerTranslations(locale, messages)` | Adds `{ "<English text>": "<translation>" }` to the translations of a language. |
| `registerSettingsPanel(component)` | Replaces the generated settings form. See [Settings Panel](#settings-panel). |
| `http` | HTTP client for the plugin's own [HTTP endpoints](./http.md), based at `./api/plugins/<plugin id>/http`. Resolves with the full response. |
| `wsUrl(path)` | The URL of a WebSocket to `path` under the plugin's HTTP endpoints, with what Nginx UI needs to accept it. Optional. |
| `loadChunk(name)` | Loads a declared [chunk](#chunks). Optional. |
| `coreHttp` | Client for the Nginx UI REST API. Resolves with the response body. Requires the approved `core_api` permission: every call without it rejects, except the `GET /dns_credentials` compatibility shortcut described under [Host Dialogs](#host-dialogs), see [Permissions in the Browser](./permissions.md#permissions-in-the-browser). The deprecated `window.NginxUI.shared.http` is removed. The check keeps honest bundles to their declarations; it is not a security boundary. Static pages are isolated instead: they run in a sandboxed frame and use [the page bridge](./pages.md#calling-the-plugin). |
| `manifest` | The plugin's manifest. |
| `host` | Read-only `{ theme, locale, nodeId, username }`. |

### Breaking Changes in the Browser Runtime {#browser-runtime-breaking-changes}

These changes reach the browser bundle, not the plugin protocol: `api_version`
stays `1`. They belong to the first release that ships them; raise the plugin's
major version and set `min_nginx_ui_version` to that release.

- `registry.coreHttp` rejects every call of a plugin without approved
  `core_api`, except the `GET /dns_credentials` compatibility shortcut below,
  and `window.NginxUI.shared.http` is removed. Declare `core_api` and use
  `registry.coreHttp`, see
  [Permissions in the Browser](./permissions.md#permissions-in-the-browser).
  Adding `core_api` in an update keeps the plugin stopped until the operator
  approves the new permission.
- Static pages no longer share the host origin: they are sandboxed, the
  `nginx-ui:token` message is removed and a page calls its plugin through
  `nginx-ui:http`, see [Static Pages](./pages.md#calling-the-plugin). A page
  targets `location.origin` and checks `event.source` and `event.origin`:
  messages from the page arrive with origin `null`, host replies carry the
  Nginx UI origin.
- The host document sets `frame-src 'self'`, so a plugin page cannot navigate
  its frame to another origin and a browser bundle cannot embed a cross-origin
  frame.

Text in the interface uses the gettext of Nginx UI: write English source
strings and ship their translations with `registerTranslations`. The same
translations serve the labels of [slots](./slots.md), of the DNS-01
credential form and of the processing indicator, and the names of the
capability entries the manifest declares, such as a notify channel or a
deploy target, together with the `display_name` and `help_text` of their
configuration form fields. Translations from
[`content.locales`](./capabilities/content.md#translations) serve those texts
as well, so a plugin can translate them without a bundle.

The Nginx UI interface wins over plugin translations: a text that Nginx UI
already translates keeps its own wording. When two plugins translate the same
English text, the lowest plugin id wins, regardless of load order. Plugin
translations survive a language switch, and an empty translation is ignored,
so the English text shows instead of a blank. English is the source language
and its texts are used as they are, so register translations only for other
languages, keyed by the English text.

### WebSockets

A browser cannot send headers with a WebSocket, so Nginx UI puts what it needs
into the URL. Always ask the registry for that URL:

```ts
const socket = registry.wsUrl ? new WebSocket(registry.wsUrl('/events')) : undefined
```

The URL uses `wss:` on pages served over HTTPS, reaches the node the person
selected and carries credentials that Nginx UI removes before the request
reaches the plugin. Never build such a URL yourself. On versions without
`wsUrl`, treat live updates as unavailable.

### Settings Panel

`registerSettingsPanel(component)` replaces the form generated from
`settings_schema` with a component of your own. It receives `settings`, the
current values, and `save(settings)`, which stores new values and sends them to
the process.

A stored secret never reaches the panel. Before Nginx UI answers the browser,
it replaces the value of every field that `settings_schema` declares as
`secret` with the placeholder `__NGINX_UI_REDACTED__`, and that is what
`settings` holds for it. A secret that has no value, stored or `default`,
stays empty or absent.

Only that declaration marks a value as a secret. Keep `settings_schema` in the
manifest even when the panel replaces its form: a field of any other type
reaches the browser as stored, and so does every value of a plugin without
`settings_schema`.

`save(settings)` treats a `secret` field by the value it gets:

| Value | What Nginx UI stores |
| --- | --- |
| `__NGINX_UI_REDACTED__` | The secret it already stores. Nothing, when it stores none. |
| Key left out | The value it already stores. This holds for a field of any type. |
| `""` | The empty string, which clears the secret. |
| Any other string | That string, as the new secret. |

A save fails, and nothing is stored, when a `required` field ends up without
a value: sent as `""` or an empty list, or left out or sent as the placeholder
while nothing is stored for it. A `default` does not count. A save also
fails when it keeps a stored secret, by the placeholder or by leaving the key
out, while a setting that the secret's `bound_to` lists changed; Nginx UI
shows an error that names the secret and the setting, and the person has to
enter that secret again, see
[Which Secrets a Save Keeps](./lifecycle.md#which-secrets-a-save-keeps).
Nginx UI stores only the keys `settings_schema` declares and drops the rest. None of this
applies to a plugin without `settings_schema`: `save` stores exactly the values
it receives, so a key left out is removed. After a save, `settings` holds the stored values again, with the secrets
replaced as before, and a running process receives the real values in
[`plugin.configure`](./lifecycle.md#settings).

`save` resolves once the values are stored. When the save fails it rejects
with an `Error` whose `message` says what failed. Nginx UI already shows that
text above the panel, unless the person dismissed the second factor prompt, so
the panel does not need to repeat it. When the save was refused because a
setting a secret is bound to changed, the error's `field` names that secret,
so the panel can ask for it again. Catch the rejection even when the panel has
nothing to add, or the browser logs it as unhandled. On an older Nginx UI,
`save` resolves even when the save fails.

So show a field whose value is the placeholder as set, never as text to read,
and pass the placeholder back unless the person entered a new secret. The
placeholder means something only to `save`, and only in a field declared
`secret`: a field of any other type stores it as text. Nginx UI forwards the
body of a request the panel sends to the plugin's own
[HTTP endpoints](./http.md) unchanged, so the plugin receives the placeholder
there as an ordinary string, see
[Using a Stored Secret](./permissions.md#using-a-stored-secret).

Saving passes the same check as installing or enabling a plugin. When the
signed in account has a second factor, a one-time password or a passkey, the
save needs a secure session: Nginx UI asks for the second factor when the page
holds no valid one, then repeats the save. An account without a second factor
is not asked, and neither is a service token with the `api:write` scope or a
cluster controller that syncs settings to its nodes. Do not take a saved value
as proof that someone passed a second factor. The public demo refuses every
save.

When the manifest declares `settings_schema.test`, the component also receives
`test(settings)`. It asks the process to
[test the settings](./lifecycle.md#testing-settings) without storing them and
resolves with `{ ok, message, field? }`. It never rejects: a failed call, a
refused test or a plugin error all resolve with `ok: false`. Leave a secret as
the placeholder in `settings` to test with the stored one. When the test is
refused because a setting the secret is bound to changed, `field` names that
secret, so the panel can ask for it again. `test` is
`undefined` when the manifest declares no test or on an older Nginx UI, so
check for it before showing a Test button:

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

Do not add an HTTP endpoint of your own that tests with the stored secret:
see [Testing Settings](./lifecycle.md#testing-settings) for why.

### Host Dialogs

`window.NginxUI.shared.ui` exposes dialogs of Nginx UI a bundle can reuse.
`openDnsCredentialEditor()` opens the DNS credential editor and resolves with
the created credential, or `undefined` when the person cancels. Check that a
member exists before calling it.

`listDnsCredentials()` resolves with every stored DNS credential of the
selected node as `{ id, name, code, provider?, provider_code? }`, and rejects
when the list cannot be read. It never returns a credential's configuration or
secrets and needs no permission, so a DNS-01 form can offer the stored
credentials without `core_api`. A bundle without `core_api` that still calls
`registry.coreHttp.get('/dns_credentials')` gets the same list from this helper
as a compatibility shortcut; every other `coreHttp` call rejects.

## Chunks

Heavy code, such as a dashboard with charts, can live in chunks the bundle
loads when a page first needs it. Each chunk is its own IIFE file, built like
the entry, and hands its exports over while its script runs:

```js
window.NginxUI.registerChunk('io.github.example.myplugin', 'dashboard', { Dashboard })
```

The entry loads it by name, for example as an async route component:

```ts
registry.registerRoute({
  path: 'myplugin/dashboard',
  component: defineAsyncComponent(async () => {
    const { Dashboard } = await registry.loadChunk!('dashboard') as { Dashboard: Component }
    return Dashboard
  }),
})
```

- Every chunk is declared in `webapp.chunks`: a name matching
  `^[a-z0-9][a-z0-9_-]{0,31}$` and a `.js` path in the package that is not the
  entry and not used by another chunk. `chunks` requires `bundle_path`.
- `loadChunk` loads each chunk once per page; later calls get the same
  exports. An undeclared name, a file that fails to load or a script that does
  not call `registerChunk` with the plugin id and that name rejects the
  promise.
- A chunk has no stylesheet of its own: put its styles into the one
  stylesheet, or have the chunk add a scoped `<style>` element itself.

`loadChunk` is optional in older versions of Nginx UI. Feature-detect it when
your bundle has to work there.

## Charts

Nginx UI v3.2.0 or later lends its own [ECharts](https://echarts.apache.org)
and [vue-echarts](https://github.com/ecomfe/vue-echarts) to bundles. Ask for
them with `window.NginxUI.shared.loadEcharts()`. The first call downloads the
library with every chart type below, about 230 KB compressed, mostly the same
files a page of Nginx UI with a chart loads; every call resolves with the same
object:

| Member | Contents |
| --- | --- |
| `core` | `echarts/core`: `use`, `init`, `registerMap`, `registerTheme`, `graphic` and the rest of the core API. |
| `charts` | `BarChart`, `GaugeChart`, `LineChart`, `MapChart`, `PieChart` |
| `components` | `GridComponent`, `LegendComponent`, `TitleComponent`, `TooltipComponent`, `VisualMapComponent` |
| `renderers` | `CanvasRenderer` |
| `vueEcharts` | `vue-echarts`, whose `default` export is the `VChart` component. |

These are the charts and components Nginx UI draws with itself, plus
`PieChart`, shared for plugins that draw pie or donut charts. Sharing
more makes every chart page of Nginx UI load more as well, so a later version
may change the list: check a member before passing it to `core.use`. A bundle
that needs another chart type or component cannot add it to the shared `core`,
since it would bring a second copy of the ECharts internals with it. Such a
bundle ships a complete ECharts of its own instead, imported from `echarts`,
together with its own `vue-echarts` if it uses one, because `VChart` draws
with the `echarts/core` it was built against. It maps nothing onto
`window.NginxUI.shared.echarts` and never mixes the two.

`loadEcharts` is offered to bundles and their chunks, which run in the Nginx
UI page. [Static pages](./pages.md#sandbox) run in a sandboxed frame with an
opaque origin and cannot reach `window.NginxUI`, so a page that draws charts
ships its own chart library with the page.

```ts
import { defineAsyncComponent, h } from 'vue'

// In setup(registry). ECharts loads when the chart first renders, not with
// the bundle.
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

The ECharts `dark` theme paints a background of its own, so set
`backgroundColor` to `transparent` to keep the card behind the chart visible.

The example imports nothing from ECharts, so it works with any build setup and
needs no option of the
[@nginxui/plugin-sdk](https://github.com/nginxui/plugin-sdk-web) preset. A
[chunk](#chunks) can also import `echarts/core`, `echarts/charts`,
`echarts/components`, `echarts/renderers` and `vue-echarts` like any other
module when they are mapped onto `window.NginxUI.shared.echarts.core`,
`.charts`, `.components`, `.renderers` and `.vueEcharts`. That object exists
only once `loadEcharts()` resolved, so load such a chunk after it:

```ts
await window.NginxUI.shared.loadEcharts!()
const { Dashboard } = await registry.loadChunk!('dashboard') as { Dashboard: Component }
```

From @nginxui/plugin-sdk 0.1.3 on, the preset does that mapping: pass
`sharedEcharts: true` to both `nginxUiChunkPlugin` and `nginxUiPlugin`. The
first maps the imports of the chunk, the second declares the `echarts` and
`vue-echarts` ranges in `webapp.shared`. A bundle that keeps working without
its charts on an older Nginx UI (see below) passes it to `nginxUiChunkPlugin`
only and checks that `loadEcharts` exists before loading the chunk.

Mapping them by hand needs care with the default import of `vue-echarts`, or it
receives the whole object instead of `VChart`. Rollup (Vite 7 and older) reads
it correctly only with `output.interop` set to `'auto'`. Rolldown (Vite 8) has
no such option and, when the plugin's `package.json` has `"type": "module"`,
ignores the `__esModule` marker Nginx UI sets. In that case, map `vue-echarts`
onto a small module of your own instead of a global, one that exports
`window.NginxUI.shared.echarts.vueEcharts.default` as its `default` and the
named exports you use, such as `THEME_KEY`, explicitly.

Declare the versions in `webapp.shared`, for example
`"echarts": ">=6.1.0 <7", "vue-echarts": ">=8.3.2 <9"`. An older Nginx UI,
which shares neither, then skips the bundle instead of failing when the page
opens. A bundle that keeps working there without its charts leaves both out of
`webapp.shared` and checks that `loadEcharts` exists instead.

ECharts keeps one registry for the whole page, so what a bundle registers
reaches Nginx UI and every other plugin. `core.use` only adds and can be
called again. Prefix the name of every map, theme and locale you register with
your plugin id, for example `io.github.example.myplugin.world`, and never
register a name you did not create: Nginx UI registers maps such as `world`
and `china` itself, and ECharts ships the `default` and `dark` themes and its
locales. Do not call `setPlatformAPI` or the hooks that act on every chart:
`registerPreprocessor`, `registerPostInit`, `registerPostUpdate`,
`registerUpdateLifecycle`, `registerLoading`, `registerAction` and
`registerTransform`.

## Shared Library Versions

Before it loads a bundle, Nginx UI checks every range in `webapp.shared`
against the versions it runs (`window.NginxUI.shared.versions`). A bundle that
names a library Nginx UI does not share, or a range the running version does
not satisfy, is skipped with a warning in the browser console, and the rest of
the interface keeps working. Keep the ranges as wide as your bundle allows.

The shared libraries are `vue`, `vue-router`, `pinia`, `antdv-next` and
`@vueuse/core`, and on Nginx UI v3.2.0 or later also `echarts` and
`vue-echarts`.

## Developing

Load a bundle from a local development server without packaging it, see
[Develop and Debug](./development.md#developing-a-browser-bundle).
