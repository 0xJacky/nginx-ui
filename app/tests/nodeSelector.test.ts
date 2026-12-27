import type { Component } from 'vue'
import { readFileSync } from 'node:fs'
import { compileScript, parse } from '@vue/compiler-sfc'
import { Checkbox, CheckboxGroup } from 'antdv-next'
import { plugin, Transpiler } from 'bun'
import { afterEach, beforeEach, describe, expect, mock, test } from 'bun:test'
import * as pinia from 'pinia'
import * as vue from 'vue'

// These tests mount the real NodeSelector.vue with the real checkbox group and
// node store. The group emits only the values of the checkboxes it renders, so
// a selected node without a checkbox is lost with the next change.

const { createRenderer, defineComponent, h, nextTick } = vue

interface ApiNode {
  id: number
  name: string
  enabled: boolean
  status: boolean
}

// The nodes registered on the server, and how the list request behaves.
let registered: ApiNode[] = []
let isListFailing = false
let onRequest = () => {}
const requests: Record<string, unknown>[] = []

// Delivers a node map as the WebSocket does.
let push: (socket: unknown, event: { data: string }) => void = () => {}

mock.module('@/api/analytic', () => ({
  default: { nodesWebSocketUrl: '' },
}))
mock.module('@/lib/websocket', () => ({
  useStoreWebSocket: (_url: string, _auto: boolean, handlers: { onMessage: typeof push }) => {
    push = handlers.onMessage
    return {
      ws: vue.shallowRef<WebSocket>(),
      open() {},
      close() {},
    }
  },
}))
mock.module('@/lib/websocket/useConnectionSupervisor', () => ({
  useConnectionSupervisor: () => ({
    start() {},
    stop() {},
  }),
}))
mock.module('@uozi-admin/request', () => ({
  http: {
    get: async (_url: string, config: { params: Record<string, unknown> }) => list(config.params),
  },
  useCurdApi: () => ({
    getList: async (params: Record<string, unknown>) => list(params),
  }),
  extendCurdApi: (api: object, extra: object) => ({
    ...api,
    ...extra,
  }),
}))

// Answers like GET /api/nodes: one page of at most page_size nodes.
function list(params: Record<string, unknown>) {
  requests.push(params)
  onRequest()
  if (isListFailing)
    throw new Error('forbidden')
  const matching = registered.filter(node => params.enabled === undefined || node.enabled === params.enabled)
  const size = Number(params.page_size ?? 10)
  const page = Number(params.page ?? 1)
  return {
    data: matching.slice((page - 1) * size, page * size),
    pagination: {
      current_page: page,
      total_pages: Math.ceil(matching.length / size),
    },
  }
}

Object.assign(globalThis, vue, {
  defineStore: pinia.defineStore,
  $gettext: (message: string) => message,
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

function findAll(node: FakeNode, tag: string, found: FakeNode[] = []) {
  if (node.tag === tag)
    found.push(node)
  node.children.forEach(child => findAll(child, tag, found))
  return found
}

function textOf(node: FakeNode): string {
  return node.text + node.children.map(textOf).join('')
}

async function flush() {
  for (let round = 0; round < 5; round++) {
    await nextTick()
    await new Promise(resolve => setTimeout(resolve))
  }
}

const NodeSelector: Component = (await import('../src/components/NodeSelector/NodeSelector.vue')).default
const NodeCard: Component = (await import('../src/components/NodeCard/NodeCard.vue')).default
const { resetNodeScope } = await import('../src/lib/node/nodeScope')
const { useNodeAvailabilityStore } = await import('../src/pinia/moudule/nodeAvailability')

const online: ApiNode = {
  id: 1,
  name: 'online',
  enabled: true,
  status: true,
}
const offline: ApiNode = {
  id: 2,
  name: 'offline',
  enabled: true,
  status: false,
}
const disabled: ApiNode = {
  id: 3,
  name: 'paused',
  enabled: false,
  status: false,
}
const otherDisabled: ApiNode = {
  id: 4,
  name: 'unused',
  enabled: false,
  status: false,
}

let unmount = () => {}

async function render(selected: number[] | undefined, props: Record<string, unknown> = {}) {
  const target = vue.ref(selected)
  const root = createNode('root')
  const stub = (tag: string) => defineComponent((_, { slots }) => () => h(tag, slots.default?.()))
  const app = createApp(defineComponent(() => () => h(NodeSelector, {
    'hiddenLocal': true,
    ...props,
    'target': target.value,
    'onUpdate:target': (value: number[]) => { target.value = value },
  })))
  app.use(pinia.createPinia())
  app.config.globalProperties.$gettext = (message: string) => message
  app.component('ACheckboxGroup', CheckboxGroup)
  app.component('ACheckbox', Checkbox)
  app.component('ARow', stub('row'))
  app.component('ACol', stub('col'))
  app.component('ATag', stub('tag'))
  app.component('AEmpty', stub('empty'))
  await useNodeAvailabilityStore().initialize()
  app.mount(root)
  unmount = () => app.unmount()
  await flush()

  return {
    target,
    // Each row as "name [tag]", in the order shown.
    rows: () => findAll(root, 'col').map(col => {
      const tag = findAll(col, 'tag').map(textOf).join()
      return `${findAll(col, 'label').map(textOf).join()} [${tag}]`.replace(/\s+/g, ' ').trim()
    }),
    isEmpty: () => findAll(root, 'empty').length > 0,
    async toggle(name: string) {
      const col = findAll(root, 'col').find(item => textOf(item).includes(name))
      const input = findAll(col!, 'input')[0]
      const checked = !input.props.checked
      ;(input.props.onChange as (event: unknown) => void)({
        target: { checked },
        stopPropagation() {},
        preventDefault() {},
      })
      await flush()
    },
  }
}

beforeEach(() => {
  registered = [
    online,
    offline,
    disabled,
    otherDisabled,
  ]
  isListFailing = false
  onRequest = () => {}
  requests.length = 0
})
afterEach(() => unmount())

describe('a selected disabled node', () => {
  test('is listed as disabled, while one that is not selected stays hidden', async () => {
    const selector = await render([1, 3])
    expect(selector.rows()).toEqual(['online [Online]', 'offline [Offline]', 'paused [Disabled]'])
  })

  test('stays selected when other nodes are added and removed', async () => {
    const selector = await render([1, 3])
    await selector.toggle('offline')
    expect(selector.target.value?.toSorted()).toEqual([1, 2, 3])
    await selector.toggle('online')
    expect(selector.target.value?.toSorted()).toEqual([2, 3])
    await selector.toggle('offline')
    expect(selector.target.value).toEqual([3])
  })

  test('can be removed on purpose', async () => {
    const selector = await render([1, 3])
    await selector.toggle('paused')
    expect(selector.target.value).toEqual([1])
    expect(selector.rows()).toEqual(['online [Online]', 'offline [Offline]'])
  })

  test('is listed when no node is enabled', async () => {
    registered = [disabled]
    const selector = await render([3])
    expect(selector.isEmpty()).toBe(false)
    expect(selector.rows()).toEqual(['paused [Disabled]'])
  })

  test('is found behind the first page of nodes', async () => {
    const others = Array.from({ length: 100 }, (_, index) => ({ ...otherDisabled, id: 100 + index }))
    registered = [...others, disabled]
    const selector = await render([3])
    expect(selector.rows()).toEqual(['paused [Disabled]'])
  })

  test('keeps its place when it was disabled while the page was open', async () => {
    const selector = await render([1, 2])
    registered = [
      online,
      { ...offline, enabled: false },
    ]
    push(undefined, {
      data: JSON.stringify({ 1: online }),
    })
    await flush()
    expect(selector.rows()).toEqual(['online [Online]', 'offline [Disabled]'])
    await selector.toggle('online')
    expect(selector.target.value).toEqual([2])
  })

  test('has its name in the map', async () => {
    const map = vue.ref<Record<number, string>>({})
    const selector = await render([3], {
      'map': map.value,
      'onUpdate:map': (value: Record<number, string>) => { map.value = value },
    })
    await selector.toggle('online')
    expect(map.value).toEqual({ 1: 'online', 3: 'paused' })
  })

  test('is not listed where nodes are acted on right away', async () => {
    const selector = await render([1, 3], { enabledOnly: true })
    expect(selector.rows()).toEqual(['online [Online]', 'offline [Offline]'])
    await selector.toggle('offline')
    expect(selector.target.value).toEqual([1, 2])
  })
})

describe('a selected node the server does not list', () => {
  test('stays selected until it is removed', async () => {
    const selector = await render([1, 9])
    expect(selector.rows()).toEqual(['online [Online]', 'offline [Offline]', 'Node 9 [Unavailable]'])
    await selector.toggle('offline')
    expect(selector.target.value?.toSorted()).toEqual([1, 2, 9])
    await selector.toggle('Node 9')
    expect(selector.target.value?.toSorted()).toEqual([1, 2])
  })

  test('stays selected when the nodes cannot be listed', async () => {
    isListFailing = true
    const selector = await render([3])
    push(undefined, {
      data: JSON.stringify({ 1: online }),
    })
    await flush()
    expect(selector.rows()).toEqual(['online [Online]', 'Node 3 []'])
    await selector.toggle('online')
    expect(selector.target.value?.toSorted()).toEqual([1, 3])
  })
})

test('a lookup from before a node switch is dropped', async () => {
  await render([3])
  const store = useNodeAvailabilityStore()
  expect(store.findNode(3)?.name).toBe('paused')

  onRequest = resetNodeScope
  await store.lookUpNodes([3])
  expect(store.hasLookedUpNodes).toBe(false)
  expect(store.findNode(3)).toBeUndefined()
})

test('only enabled nodes are requested when all selected ones are enabled', async () => {
  for (const selected of [
    undefined,
    [],
    [1, 2],
  ]) {
    const selector = await render(selected)
    expect(selector.rows()).toEqual(['online [Online]', 'offline [Offline]'])
    unmount()
  }
  expect(requests.every(params => params.enabled === true)).toBe(true)
})

test('the node cards of the sync preview name a disabled node', async () => {
  const root = createNode('root')
  const app = createApp(() => [1, 3, 9].map(nodeId => h(NodeCard, { nodeId })))
  app.use(pinia.createPinia())
  app.config.globalProperties.$gettext = (message: string) => message
  app.mount(root)
  unmount = () => app.unmount()
  await flush()
  expect(root.children.filter(card => card.tag === 'div').map(card => textOf(card).replace(/\s+/g, ' ').trim()))
    .toEqual(['onlineOnline', 'pausedDisabled', 'Node 9Offline'])
  expect(requests.filter(params => params.enabled === undefined)).toHaveLength(1)
})
