import type { Component } from 'vue'
import { readFileSync } from 'node:fs'
import { compileScript, parse } from '@vue/compiler-sfc'
import { plugin, Transpiler } from 'bun'
import { expect, mock, test } from 'bun:test'
import * as vue from 'vue'

// These tests mount the real plugin drawer and plugin card. The server refuses
// the log of a plugin to a read-only user, so neither may offer it to one.

const { createRenderer, defineComponent, h } = vue

const isReadOnly = vue.ref(false)
const empty = defineComponent(() => () => null)

mock.module('@/composables/useReadOnly', () => ({
  useReadOnly: () => ({ isReadOnly }),
}))
mock.module('@/gettext', () => ({
  default: { current: 'en' },
}))
mock.module('@/api/plugin', () => ({
  localizedPluginName: (item: { name: string }) => item.name,
  localizedPluginDescription: () => '',
}))
mock.module('@nginxui/plugin-market-ui', () => ({ PluginIcon: empty }))
mock.module('@vueuse/core', () => ({
  useWindowSize: () => ({
    width: vue.ref(1280),
  }),
}))
const views = '../src/views/system/plugins'
for (const name of [
  'LogsPanel',
  'PluginOverview',
  'SettingsPanel',
  'TrustTag',
  'SyncPolicyEditor',
])
  mock.module(`${views}/${name}.vue`, () => ({ default: empty }))
mock.module(`${views}/capabilities`, () => ({
  capabilityIcon: () => '',
  capabilityLabel: () => '',
}))
mock.module(`${views}/channel`, () => ({
  channelHint: () => '',
  channelLabel: () => '',
  pluginChannel: () => 'stable',
}))
mock.module(`${views}/conflicts`, () => ({
  conflictNote: () => '',
}))
mock.module(`${views}/memory`, () => ({
  formatMemory: () => '',
  isBelowRecommended: () => false,
  memoryWarning: () => '',
  useSystemMemory: () => vue.ref(0),
}))
mock.module(`${views}/presets`, () => ({
  isToggleDisabled: () => false,
  needsAttention: () => false,
  statusOf: () => ({
    badge: 'success',
    label: () => 'Running',
  }),
}))
mock.module(`${views}/useConflicts`, () => ({
  useConflictNames: () => vue.ref([]),
}))

const translate = (message: string) => message
Object.assign(globalThis, vue, { $gettext: translate })

// Run the real components, compiled the way the build does it.
plugin({
  name: 'vue-sfc',
  setup(build) {
    build.onLoad({ filter: /\.vue$/ }, ({ path }) => {
      const { descriptor } = parse(readFileSync(path, 'utf8'), { filename: path })
      const { content } = compileScript(descriptor, { id: path, inlineTemplate: true })
      return {
        contents: new Transpiler({ loader: 'ts' }).transformSync(content),
        loader: 'js',
      }
    })
  },
})

const PluginDrawer: Component = (await import('../src/views/system/plugins/PluginDrawer.vue')).default
const InstalledPluginCard: Component = (await import('../src/views/system/plugins/InstalledPluginCard.vue')).default

// A renderer without a DOM. Only the props given to the stubs matter here.
const { createApp } = createRenderer<object, object>({
  createElement: () => ({}),
  createText: () => ({}),
  createComment: () => ({}),
  setText() {},
  setElementText() {},
  patchProp() {},
  parentNode: () => null,
  nextSibling: () => null,
  insert() {},
  remove() {},
})

/** Mounts a component and returns the props every stub was rendered with. */
function render(component: Component, props: Record<string, unknown>) {
  const rendered: { name: string, attrs: Record<string, unknown> }[] = []
  const app = createApp(() => h(component, {
    plugin: { id: 'official.alpha', name: 'Alpha', enabled: true },
    hasNodes: false,
    ...props,
  }))
  app.config.globalProperties.$gettext = translate as typeof app.config.globalProperties.$gettext
  for (const name of [
    'ADrawer',
    'ATabs',
    'ATooltip',
    'ABadge',
    'ASwitch',
    'AButton',
    'ADropdown',
    'ATag',
  ]) {
    app.component(name, defineComponent({
      inheritAttrs: false,
      setup: (_, { attrs, slots }) => () => {
        rendered.push({
          name,
          attrs: { ...attrs },
        })
        return h('div', slots.default?.())
      },
    }))
  }
  app.mount({})
  app.unmount()
  return rendered
}

function drawerTabs() {
  const tabs = render(PluginDrawer, { open: true, tab: 'overview' }).find(item => item.name === 'ATabs')!
  return (tabs.attrs.items as { key: string }[]).map(item => item.key)
}

function cardButtons() {
  return render(InstalledPluginCard, {})
    .filter(item => item.name === 'AButton')
    .map(item => item.attrs['aria-label'])
}

test('an administrator can open the log of a plugin', () => {
  isReadOnly.value = false
  expect(drawerTabs()).toEqual(['overview', 'settings', 'logs'])
  expect(cardButtons()).toContain('Logs')
})

test('a read-only user is not offered the log of a plugin', () => {
  isReadOnly.value = true
  expect(drawerTabs()).toEqual(['overview', 'settings'])
  expect(cardButtons()).toContain('Settings')
  expect(cardButtons()).not.toContain('Logs')
})
