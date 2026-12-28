import type { Component } from 'vue'
import type { PluginNodeResult } from '../src/api/plugin_sync'
import { readFileSync } from 'node:fs'
import { compileScript, parse } from '@vue/compiler-sfc'
import { Checkbox, CheckboxGroup } from 'antdv-next'
import { plugin, Transpiler } from 'bun'
import { afterEach, beforeEach, describe, expect, mock, test } from 'bun:test'
import * as pinia from 'pinia'
import * as vue from 'vue'

// These tests mount the real SyncNodesModal.vue with the real node selector and
// node store, against a server that answers a sync like SyncPluginToNodes does.

const { createRenderer, defineComponent, h, nextTick } = vue

interface ApiNode {
  id: number
  name: string
  enabled: boolean
  status: boolean
  accept_plugin_sync: boolean
}

function apiNode(id: number, name: string, overrides: Partial<ApiNode> = {}): ApiNode {
  return {
    id,
    name,
    enabled: true,
    status: true,
    accept_plugin_sync: true,
    ...overrides,
  }
}

let registered: ApiNode[] = []
// The target set stored on the plugin.
let policy: number[] = []
let isListFailing = false
let failing: number[] = []
// The node ids of every sync request.
const requests: number[][] = []
const toasts: string[] = []

function sync(nodeIds: number[]) {
  requests.push(nodeIds)
  const targets = nodeIds.length > 0
    ? nodeIds
    : policy
  const results = registered
    .filter(node => node.enabled && (targets.length === 0 || targets.includes(node.id)))
    .map((node): PluginNodeResult => ({
      node_id: node.id,
      node: node.name,
      plugin_id: 'official.alpha',
      success: !failing.includes(node.id),
      state: node.accept_plugin_sync
        ? 'in_sync'
        : 'opted_out',
      actions: node.accept_plugin_sync
        ? ['installed']
        : [],
    }))
  return { results }
}

function list({ enabled }: { enabled?: boolean }) {
  if (isListFailing)
    throw new Error('forbidden')
  return {
    data: registered.filter(node => enabled === undefined || node.enabled === enabled),
  }
}

function matrix() {
  return {
    nodes: registered.filter(node => node.enabled),
    rows: [
      {
        plugin_id: 'official.alpha',
        name: 'Alpha',
        version: '1.0.0',
        cells: [],
      },
    ],
  }
}

mock.module('@/api/analytic', () => ({
  default: { nodesWebSocketUrl: '' },
}))
mock.module('@/lib/websocket', () => ({
  useStoreWebSocket: () => ({
    ws: vue.shallowRef<WebSocket>(),
  }),
}))
mock.module('@/lib/websocket/useConnectionSupervisor', () => ({
  useConnectionSupervisor: () => ({}),
}))
mock.module('@/lib/http', () => ({
  getErrorMessage: (_error: unknown, fallback: string) => fallback,
}))
mock.module('@/api/plugin', () => ({
  localizedPluginName: (item: { name: string }) => item.name,
}))
mock.module('@uozi-admin/request', () => ({
  http: {
    get: async (url: string, config?: { params: { enabled?: boolean } }) => (url === '/plugins/matrix'
      ? matrix()
      : list(config!.params)),
    post: async (_url: string, body: { node_ids: number[] }) => sync(body.node_ids),
  },
  useCurdApi: () => ({
    getList: async (params: { enabled?: boolean }) => list(params),
  }),
  extendCurdApi: (api: object, extra: object) => ({
    ...api,
    ...extra,
  }),
}))

mock.module('../src/views/system/plugins/inventory', () => ({
  usePluginInventory: () => ({
    plugins: vue.ref([]),
  }),
}))

function translate(message: string, params: Record<string, string> = {}) {
  return message.replace(/%\{(\w+)\}/g, (_, key: string) => params[key])
}

Object.assign(globalThis, vue, {
  defineStore: pinia.defineStore,
  $gettext: translate,
  useGlobalApp: () => ({
    message: {
      success: (text: string) => toasts.push(`success: ${text}`),
      warning: (text: string) => toasts.push(`warning: ${text}`),
      error: (text: string) => toasts.push(`error: ${text}`),
    },
  }),
})

// Run the real component, compiled the way the build does it.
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

interface FakeNode {
  tag: string
  text: string
  props: Record<string, unknown>
  parent: FakeNode | null
  children: FakeNode[]
}

function createNode(tag = '', text = ''): FakeNode {
  return {
    tag,
    text,
    props: {},
    parent: null,
    children: [],
  }
}

// A renderer without a DOM that keeps the props and text it is given.
const { createApp } = createRenderer<FakeNode, FakeNode>({
  createElement: tag => createNode(tag),
  createText: text => createNode('#text', text),
  createComment: () => createNode('#comment'),
  setText(node, text) { node.text = text },
  setElementText(node, text) {
    node.children = [
      createNode('#text', text),
    ]
  },
  patchProp(node, key, _prev, next) { node.props[key] = next },
  parentNode: node => node.parent,
  nextSibling: node => node.parent?.children[node.parent.children.indexOf(node) + 1] ?? null,
  insert(node, parent, anchor) {
    if (node.parent)
      node.parent.children.splice(node.parent.children.indexOf(node), 1)
    node.parent = parent
    parent.children.splice(anchor
      ? parent.children.indexOf(anchor)
      : parent.children.length, 0, node)
  },
  remove(node) {
    node.parent?.children.splice(node.parent.children.indexOf(node), 1)
    node.parent = null
  },
})

function findAll(node: FakeNode, matches: (node: FakeNode) => boolean, found: FakeNode[] = []) {
  if (matches(node))
    found.push(node)
  node.children.forEach(child => findAll(child, matches, found))
  return found
}

function textOf(node: FakeNode): string {
  return (node.text + node.children.map(textOf).join(' ')).replace(/\s+/g, ' ').trim()
}

async function flush() {
  for (let round = 0; round < 5; round++) {
    await nextTick()
    await new Promise(resolve => setTimeout(resolve))
  }
}

const SyncNodesModal: Component = (await import('../src/views/system/plugins/SyncNodesModal.vue')).default
const PluginMatrix: Component = (await import('../src/views/system/plugins/PluginMatrix.vue')).default
const { useNodeAvailabilityStore } = await import('../src/pinia/moudule/nodeAvailability')

const ALL_NODES_HINT = 'Leave every node unchecked to sync to all child nodes.'
const NONE_ENABLED = 'None of the selected nodes is enabled. Enable one of them or select another node.'
const NOT_SYNCED = 'warning: The plugin was not synchronized to any node'

let unmount = () => {}

function stub(tag: string) {
  return defineComponent({
    inheritAttrs: false,
    setup: (_, { attrs, slots }) => () => h(tag, attrs, slots.default?.()),
  })
}

async function openDialog(storedPolicy: number[]) {
  policy = storedPolicy
  const open = vue.ref(false)
  const root = createNode('root')
  const app = createApp(() => h(SyncNodesModal, {
    'plugin': {
      id: 'official.alpha',
      name: 'Alpha',
      sync_node_ids: policy,
    },
    'open': open.value,
    'onUpdate:open': (value: boolean) => { open.value = value },
  }))
  app.use(pinia.createPinia())
  app.config.globalProperties.$gettext = translate as typeof app.config.globalProperties.$gettext
  app.component('ACheckboxGroup', CheckboxGroup)
  app.component('ACheckbox', Checkbox)
  Object.entries({
    AModal: 'modal',
    ARow: 'row',
    ACol: 'col',
    ATag: 'tag',
    ATooltip: 'tooltip',
    AAlert: 'alert',
    AEmpty: 'empty',
  }).forEach(([name, tag]) => app.component(name, stub(tag)))
  await useNodeAvailabilityStore().initialize()
  app.mount(root)
  unmount = () => app.unmount()
  open.value = true
  await flush()

  const byTag = (tag: string) => findAll(root, node => node.tag === tag)
  const modal = byTag('modal')[0]
  const isBlocked = () => Boolean((modal.props['ok-button-props'] as { disabled?: boolean } | undefined)?.disabled)
  return {
    text: () => textOf(modal),
    alerts: () => byTag('alert').map(alert => alert.props.title),
    // Each row as "name tag", with a leading * when it is checked.
    rows: () => byTag('col').map(col =>
      `${findAll(col, node => node.tag === 'input')[0].props.checked
        ? '*'
        : ''}${textOf(col)}`),
    isBlocked,
    async toggle(name: string) {
      const col = byTag('col').find(item => textOf(item).includes(name))!
      const input = findAll(col, node => node.tag === 'input')[0]
      ;(input.props.onChange as (event: unknown) => void)({
        target: { checked: !input.props.checked },
        stopPropagation() {},
        preventDefault() {},
      })
      await flush()
    },
    async reopen() {
      open.value = false
      await flush()
      open.value = true
      await flush()
    },
    // Presses the OK button, which does nothing while it is disabled.
    async sync() {
      if (!isBlocked())
        (modal.props.onOk as () => void)()
      await flush()
    },
    results: () => findAll(root, node => node.props.class === 'sync-result-row').map(textOf),
  }
}

beforeEach(() => {
  registered = [
    apiNode(1, 'first'),
    apiNode(2, 'second'),
    apiNode(3, 'paused', { enabled: false, status: false }),
  ]
  isListFailing = false
  failing = []
  requests.length = 0
  toasts.length = 0
})
afterEach(() => unmount())

test('an empty policy still syncs to every enabled node', async () => {
  const dialog = await openDialog([])
  expect(dialog.rows()).toEqual(['first Online', 'second Online'])
  expect(dialog.text()).toContain(ALL_NODES_HINT)
  expect(dialog.alerts()).toEqual([])

  await dialog.sync()
  expect(requests).toEqual([[]])
  expect(toasts).toEqual(['success: Plugin synchronized to 2 node(s)'])
  expect(dialog.results()).toEqual(['first installed', 'second installed'])
})

describe('a policy of disabled nodes only', () => {
  test('says so and cannot be synced', async () => {
    const dialog = await openDialog([3])
    expect(dialog.rows()).toEqual(['first Online', 'second Online', '*paused Disabled'])
    expect(dialog.text()).not.toContain(ALL_NODES_HINT)
    expect(dialog.alerts()).toEqual([NONE_ENABLED])

    await dialog.sync()
    expect(requests).toEqual([])
    expect(toasts).toEqual([])
  })

  test('syncs to an enabled node that is added', async () => {
    const dialog = await openDialog([3])
    await dialog.toggle('second')
    expect(dialog.alerts()).toEqual([])

    await dialog.sync()
    expect(requests.map(ids => ids.toSorted())).toEqual([
      [2, 3],
    ])
    expect(toasts).toEqual(['success: Plugin synchronized to 1 node(s)'])
    expect(dialog.results()).toEqual(['second installed', 'paused Skipped: node disabled'])
  })

  test('does not turn into all nodes when its nodes are unchecked', async () => {
    const dialog = await openDialog([3])
    await dialog.toggle('paused')
    expect(dialog.text()).not.toContain(ALL_NODES_HINT)
    expect(dialog.alerts()).toEqual(['Please select at least one node'])
    await dialog.sync()
    expect(requests).toEqual([])
  })

  test('counts a deleted node as not enabled', async () => {
    const dialog = await openDialog([3, 9])
    expect(dialog.rows()).toEqual([
      'first Online',
      'second Online',
      '*paused Disabled',
      '*Node 9 Unavailable',
    ])
    expect(dialog.alerts()).toEqual([NONE_ENABLED])
  })

  test('is not claimed when the nodes cannot be listed', async () => {
    isListFailing = true
    const dialog = await openDialog([3])
    expect(dialog.alerts()).toEqual([])

    await dialog.sync()
    expect(toasts).toEqual([NOT_SYNCED])
    expect(dialog.results()).toEqual(['Node 3 Skipped'])
  })
})

test('the nodes are looked up again when the dialog is reopened', async () => {
  isListFailing = true
  const dialog = await openDialog([3])
  expect(dialog.alerts()).toEqual([])

  isListFailing = false
  await dialog.reopen()
  expect(dialog.alerts()).toEqual([NONE_ENABLED])

  registered[2] = apiNode(3, 'paused', { status: false })
  await dialog.reopen()
  expect(dialog.rows()).toContain('*paused Offline')
  expect(dialog.alerts()).toEqual([])
})

test('a mixed policy reports the synced and the skipped nodes', async () => {
  const dialog = await openDialog([1, 3])
  expect(dialog.rows()).toEqual(['*first Online', 'second Online', '*paused Disabled'])
  expect(dialog.text()).toContain('Disabled nodes are skipped.')
  expect(dialog.alerts()).toEqual([])

  await dialog.sync()
  expect(requests).toEqual([
    [1, 3],
  ])
  expect(toasts).toEqual(['success: Plugin synchronized to 1 node(s)'])
  expect(dialog.results()).toEqual(['first installed', 'paused Skipped: node disabled'])
})

test('a node disabled while the dialog was open is reported as skipped', async () => {
  const dialog = await openDialog([1])
  registered[0].enabled = false
  await dialog.sync()
  expect(toasts).toEqual([NOT_SYNCED])
  expect(dialog.results()).toEqual(['first Skipped: node disabled'])
})

test('no enabled node at all is not a success', async () => {
  registered = [registered[2]]
  const dialog = await openDialog([])
  await dialog.sync()
  expect(toasts).toEqual([NOT_SYNCED])
})

test('a node that opted out is not counted as synced', async () => {
  registered[1].accept_plugin_sync = false
  const dialog = await openDialog([])
  await dialog.sync()
  expect(toasts).toEqual(['success: Plugin synchronized to 1 node(s)'])
  expect(dialog.results()).toEqual(['first installed', 'second Opted out'])
})

test('a failed node is still a failure', async () => {
  failing = [2]
  const dialog = await openDialog([1, 2, 3])
  await dialog.sync()
  expect(toasts).toEqual(['warning: Some nodes could not be synchronized'])
  expect(dialog.results()).toEqual(['first installed', 'second Failed', 'paused Skipped: node disabled'])
})

test('the matrix does not report a sync to disabled nodes only as a success', async () => {
  policy = [3]
  const root = createNode('root')
  const app = createApp(PluginMatrix)
  // The components of the hidden parts of the page are not needed here.
  app.config.warnHandler = () => {}
  app.config.globalProperties.$gettext = translate as typeof app.config.globalProperties.$gettext
  app.component('ASelect', stub('select'))
  app.component('AButton', stub('button'))
  // Shows the action cell of each row, which is where a row is synced.
  app.component('ATable', defineComponent({
    inheritAttrs: false,
    setup: (_, { attrs, slots }) => () => (attrs['data-source'] as object[]).map(record =>
      slots.bodyCell?.({
        column: { dataIndex: 'action' },
        record,
      })),
  }))
  app.mount(root)
  unmount = () => app.unmount()
  await flush()

  const button = findAll(root, node => node.tag === 'button' && textOf(node) === 'Sync to all')[0]
  ;(button.props.onClick as () => void)()
  await flush()
  expect(requests).toEqual([[]])
  expect(toasts).toEqual([NOT_SYNCED])
})
