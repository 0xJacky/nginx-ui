import type { Component } from 'vue'
import type { DNSRecord } from '@/api/dns'
import type { NgxServer } from '@/api/ngx'
import type { Site } from '@/api/site'
import { readFileSync } from 'node:fs'
import { compileScript, parse } from '@vue/compiler-sfc'
import { plugin, Transpiler } from 'bun'
import { afterEach, beforeEach, describe, expect, mock, test } from 'bun:test'
import { createPinia, defineStore, setActivePinia, storeToRefs } from 'pinia'
import * as vue from 'vue'

// These tests mount the real DNS panel of the site editor on the real editor
// store. Only the API, the DNS store and the UI components are replaced.

const { createRenderer, nextTick, ref } = vue

const messages: [type: string, text: string][] = []
const saved: Record<string, unknown>[] = []
const created: { name: string, type: string, content: string }[] = []
let providerRecords: DNSRecord[] = []
let wizardServers: NgxServer[] = []

function record(id: string, name: string, type = 'A'): DNSRecord {
  return {
    id,
    name,
    type,
    content: '192.0.2.1',
    ttl: 600,
  }
}

function server(params: string): NgxServer {
  const directive = { directive: 'server_name', params }
  return {
    directives: [directive],
    locations: [],
  }
}

function note(type: string) {
  return (text: string) => messages.push([type, text])
}

function $gettext(message: string, args: Record<string, string> = {}) {
  return message.replace(/%\{(\w+)\}/g, (match, key: string) => args[key] ?? match)
}

Object.assign(globalThis, {
  ...vue,
  defineStore,
  storeToRefs,
  $gettext,
  useRoute: () => ({ query: {} }),
  useRouter: () => ({
    replace() {},
  }),
  useGlobalApp: () => ({
    message: {
      success: note('success'),
      warning: note('warning'),
      error: note('error'),
      info: note('info'),
    },
  }),
})

const { useNgxConfigStore } = await import('../src/components/NgxConfigEditor/store')

mock.module('antdv-next', () => ({ Tag: 'ATag' }))
mock.module('@/composables/useReadOnly', () => ({
  useReadOnly: () => ({
    isReadOnly: ref(false),
  }),
}))
mock.module('@/composables/useRestrictedDirectives', () => ({
  isRestrictedDirectivesNotApplied: () => false,
  useRestrictedDirectives: () => ({
    withConfirmation: (run: () => unknown) => run(),
  }),
}))
mock.module('@/lib/http/error', () => ({
  translateError: async (error: unknown) => String(error),
}))
mock.module('@/components/CodeEditor', () => ({ default: 'CodeEditor' }))
mock.module('@/api/config', () => ({ default: {} }))
mock.module('@/api/auto_cert', () => ({
  default: {
    get_dns_providers: async () => [
      { code: 'cloudflare', record_management: true },
      { code: 'custom', record_management: true },
      { code: 'unsupported', record_management: false },
    ],
  },
}))
mock.module('@/api/ngx', () => ({
  default: {
    build_config: async () => ({ content: 'built' }),
  },
}))
mock.module('@/api/site', () => ({
  default: {
    get_default_template: async () => ({
      tokenized: { name: '', servers: [], upstreams: [] },
    }),
    updateItem: async (_name: string, payload: Record<string, unknown>) => {
      saved.push(JSON.parse(JSON.stringify(payload)))
      return { ...payload, name: 'site', config: payload.content }
    },
  },
}))
mock.module('@/pinia/moudule/dns', () => {
  const store = {
    domains: [
      {
        id: 1,
        domain: 'example.com',
        dns_credential: {
          id: 1,
          name: 'test',
          provider: 'cloudflare',
          provider_code: 'cloudflare',
        },
      },
      {
        id: 2,
        domain: 'plugin.example',
        dns_credential: {
          id: 2,
          name: 'plugin',
          provider: 'custom',
          provider_code: 'custom',
        },
      },
      {
        id: 3,
        domain: 'unsupported.example',
        dns_credential: {
          id: 3,
          name: 'unsupported',
          provider: 'unsupported',
          provider_code: 'unsupported',
        },
      },
    ],
    records: [] as DNSRecord[],
    fetchDomains: async () => {},
    fetchRecords: async () => {
      store.records = [...providerRecords]
    },
    createRecord: async (_domainId: number, payload: { name: string, type: string, content: string }) => {
      created.push(payload)
      const newRecord = {
        ...record(`new-${created.length}`, payload.name, payload.type),
        content: payload.content,
      }
      providerRecords.push(newRecord)
      return newRecord
    },
  }
  return {
    useDnsStore: () => store,
  }
})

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

mock.module('@/components/NgxConfigEditor', () => ({
  default: 'NgxConfigEditor',
  DirectiveEditor: 'DirectiveEditor',
  LocationEditor: 'LocationEditor',
  useNgxConfigStore,
  Include: 'include',
}))
mock.module('../src/components/NgxConfigEditor/directive/DirectiveDocuments.vue', () => ({ default: 'DirectiveDocuments' }))

const { useSiteEditorStore } = await import('../src/views/site/site_edit/components/SiteEditor/store')
const DNSPanel: Component = (await import('../src/views/site/site_edit/components/RightPanel/DNS.vue')).default

// The Add Site wizard with only its DNS step; the other steps are stubs.
mock.module('@uozi-admin/curd', () => ({ StdSelector: 'StdSelector' }))
mock.module('@/api/namespace', () => ({ default: {} }))
mock.module('@/views/namespace/columns', () => ({ default: [] }))
mock.module('../src/views/site/components/QuickSetup/QuickSetupForm.vue', () => ({ default: 'QuickSetupForm' }))
mock.module('../src/views/site/components/QuickSetup/useQuickConfig', () => ({
  useQuickConfig: () => ({
    quickGenerating: ref(false),
    quickFormValid: ref(true),
    state: { name: 'site' },
    generate: async () => ({
      tokenized: { name: 'site', servers: wizardServers, upstreams: [] },
    }),
  }),
}))
mock.module('../src/views/site/site_edit/components/ConfigTemplate', () => ({ default: 'ConfigTemplate' }))
mock.module('../src/views/site/site_edit/components/HTTPS', () => ({
  HTTPSCard: 'HTTPSCard',
  extractSiteDomains: () => [],
  sameStringList: () => true,
  serializeNgxConfig: () => '',
}))
const SiteAdd: Component = (await import('../src/views/site/site_add/SiteAdd.vue')).default
const DNSRecordIntegration: Component = (await import('../src/views/site/site_add/components/DNSRecordIntegration.vue')).default
const DirectiveEditorItem: Component = (await import('../src/components/NgxConfigEditor/directive/DirectiveEditorItem.vue')).default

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
  setElementText(node, text) { node.text = text },
  patchProp(node, key, _prev, next) { node.props[key] = next },
  parentNode: node => node.parent,
  nextSibling: node => node.parent?.children[node.parent.children.indexOf(node) + 1] ?? null,
  insert(node, parent, anchor) {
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

let unmount = () => {}

async function flush() {
  for (let round = 0; round < 5; round++) {
    await nextTick()
    await new Promise(resolve => setTimeout(resolve))
  }
}

async function mount(component: Component, props: Record<string, unknown> = {}, provided: Record<string, unknown> = {}) {
  const root = createNode('root')
  const app = createApp(component, props)
  app.config.warnHandler = () => {}
  app.config.globalProperties.$gettext = $gettext
  for (const [key, value] of Object.entries(provided))
    app.provide(key, value)
  app.mount(root)
  unmount = () => app.unmount()
  await flush()
  return root
}

function textOf(node: FakeNode): string {
  return [
    node.text,
    ...node.children.map(textOf),
  ].join('')
}

function findAll(node: FakeNode, tag: string): FakeNode[] {
  return [
    ...(node.tag === tag
      ? [node]
      : []),
    ...node.children.flatMap(child => findAll(child, tag)),
  ]
}

function field(root: FakeNode, label: string) {
  const item = findAll(root, 'AFormItem').find(node => node.props.label === label)
  if (!item)
    throw new Error(`no form item ${label}`)
  return item
}

function button(root: FakeNode, label: string) {
  const node = findAll(root, 'AButton').find(item => textOf(item).trim() === label)
  if (!node)
    throw new Error(`no button ${label}`)
  return node
}

async function trigger(node: FakeNode, event: string, ...args: unknown[]) {
  const handlers = [node.props[event]].flat() as ((...args: unknown[]) => unknown)[]
  await Promise.all(handlers.map(handler => handler(...args)))
  await flush()
}

async function selectRecords(root: FakeNode, ...ids: string[]) {
  const select = findAll(field(root, 'DNS Record'), 'ASelect')[0]
  await trigger(select, 'onUpdate:value', ids)
  await trigger(select, 'onChange', ids)
}

async function openCreateForm(root: FakeNode) {
  const checkbox = findAll(field(root, 'DNS Record'), 'ACheckbox')[0]
  await trigger(checkbox, 'onUpdate:checked', true)
  await trigger(checkbox, 'onChange', {
    target: { checked: true },
  })
}

async function createRecord(root: FakeNode) {
  await openCreateForm(root)
  await trigger(findAll(field(root, 'IP Address / Target'), 'AInput')[0], 'onUpdate:value', '192.0.2.9')
  await trigger(button(root, 'Create DNS Record'), 'onClick')
}

interface SiteSetup {
  servers?: NgxServer[]
  advancedText?: string
  linked?: DNSRecord[]
}

async function openPanel({ servers = [], advancedText, linked = [] }: SiteSetup) {
  const store = useSiteEditorStore()
  useNgxConfigStore().setNgxConfig({ name: 'site', servers, upstreams: [] })
  store.data = {
    name: 'site',
    dns_domain_id: linked.length
      ? 1
      : null,
    dns_records: linked.map(({ id, name, type }) => ({ id, name, type, exists: true })),
  } as Site
  if (advancedText !== undefined) {
    store.advanceMode = true
    store.configText = advancedText
  }
  const root = await mount(DNSPanel)
  if (!linked.length && findAll(root, 'AForm').length) {
    const select = findAll(field(root, 'DNS Domain'), 'ASelect')[0]
    await trigger(select, 'onUpdate:value', 1)
    await trigger(select, 'onChange', 1)
  }
  return { root, store }
}

function openBasic(...params: string[]) {
  const servers = params.map(names => server(names))
  return openPanel({ servers })
}

function serverNames() {
  return useNgxConfigStore().ngxConfig.servers.map(item => item.directives?.[0].params)
}

beforeEach(() => {
  setActivePinia(createPinia())
  messages.length = 0
  saved.length = 0
  created.length = 0
  providerRecords = [
    record('www', 'www'),
    record('www6', 'www', 'AAAA'),
    record('api', 'api'),
    record('root', '@'),
  ]
})

afterEach(() => unmount())

test.each([
  [
    'site editor',
    async () => (await openBasic('example.com')).root,
  ],
  [
    'Add Site wizard',
    async () => mount(DNSRecordIntegration, {
      serverNames: ['example.com'],
    }),
  ],
])('%s offers plugin domains only when record management is supported', async (_name, open) => {
  const root = await open()
  const options = findAll(field(root, 'DNS Domain'), 'ASelect')[0].props.options as { value: number }[]
  expect(options.map(option => option.value)).toEqual([1, 2])
})

describe('names of a linked record in server_name', () => {
  test('selecting a record keeps the names that are there', async () => {
    const { root, store } = await openBasic('example.org *.example.net ~^x\\d+$ _')
    await selectRecords(root, 'www', 'www6')

    expect(serverNames()).toEqual(['example.org *.example.net ~^x\\d+$ _ www.example.com'])
    expect(store.data.dns_records?.map(item => item.id)).toEqual(['www', 'www6'])
    expect(messages).toEqual([
      ['success', 'DNS record linked. Added to server_name: www.example.com'],
    ])
  })

  test('selecting a record whose name is there changes nothing', async () => {
    const { root } = await openBasic('Example.com  WWW.example.com')
    await selectRecords(root, 'www')

    expect(serverNames()).toEqual(['Example.com  WWW.example.com'])
    expect(messages).toEqual([
      ['success', 'DNS record linked: www.example.com'],
    ])
  })

  test('a name served by another server block is not added to the first one', async () => {
    const { root } = await openBasic('example.com', 'www.example.com')
    await selectRecords(root, 'www')

    expect(serverNames()).toEqual(['example.com', 'www.example.com'])
  })

  test.each(['_', '""'])('a new name skips the block for unknown hosts, server_name %s', async catchAll => {
    const { root } = await openBasic(catchAll, 'example.com')
    await selectRecords(root, 'www')

    expect(serverNames()).toEqual([catchAll, 'example.com www.example.com'])
  })

  test.each(['_', '""'])('a site with only server_name %s takes the new name', async catchAll => {
    const { root } = await openBasic(catchAll)
    await selectRecords(root, 'www')

    expect(serverNames()).toEqual([`${catchAll} www.example.com`])
  })

  test('creating a record keeps the names that are there', async () => {
    const { root } = await openBasic('new.example.com example.org')
    await createRecord(root)

    expect(created).toMatchObject([
      { name: 'new', content: '192.0.2.9' },
    ])
    expect(serverNames()).toEqual(['new.example.com example.org'])
  })

  test('recreating a record keeps the names that are there and saves the link', async () => {
    const { root } = await openPanel({
      servers: [
        server('example.org'),
      ],
      linked: [
        record('gone', 'old'),
      ],
    })
    await trigger(findAll(field(root, 'IP Address / Target'), 'AInput')[0], 'onUpdate:value', '192.0.2.9')
    await trigger(button(root, 'Recreate DNS Record'), 'onClick')

    expect(serverNames()).toEqual(['example.org old.example.com'])
    expect(saved).toMatchObject([
      {
        content: 'built',
        dns_records: [
          { id: 'new-1', name: 'old' },
        ],
      },
    ])
  })

  test('removing one record or the whole link leaves server_name alone', async () => {
    // The user took www.example.com out of server_name while it was linked.
    const { root, store } = await openPanel({
      servers: [
        server('example.org api.example.com'),
      ],
      linked: [
        record('www', 'www'),
        record('api', 'api'),
      ],
    })
    await selectRecords(root, 'www')
    expect(serverNames()).toEqual(['example.org api.example.com'])
    expect(messages).toEqual([])

    await selectRecords(root)
    expect(serverNames()).toEqual(['example.org api.example.com'])
    expect(store.data.dns_records).toEqual([])
  })
})

describe('Advance Mode', () => {
  const text = 'server {\n  server_name example.org; # server_name www.example.com;\n}\n'

  test('stores the link and names what to add, without a success message', async () => {
    // Switching from Basic Mode leaves the structured configuration behind.
    const { root, store } = await openPanel({
      servers: [
        server('example.org'),
      ],
      advancedText: text,
    })
    await selectRecords(root, 'www')

    expect(store.configText).toBe(text)
    expect(store.data.dns_records?.map(item => item.id)).toEqual(['www'])
    expect(messages).toEqual([
      ['warning', 'DNS record linked. The configuration text was not changed. Add to server_name: www.example.com'],
    ])

    await store.save()
    expect(saved).toMatchObject([
      {
        content: text,
        dns_records: [
          { id: 'www' },
        ],
      },
    ])
  })

  test('has nothing to add when the text already holds the name', async () => {
    const { root } = await openPanel({ advancedText: 'server { server_name example.org\n www.example.com; }' })
    await selectRecords(root, 'www')

    expect(messages).toEqual([
      ['success', 'DNS record linked: www.example.com'],
    ])
  })

  test('does not report a missing server_name that the text has', async () => {
    const { root } = await openPanel({ advancedText: text })
    expect(findAll(root, 'AAlert').map(node => node.props.title)).not.toContain('The parameter of server_name is required')
  })
})

describe('name of a new record', () => {
  test.each([
    ['*.example.com', '*'],
    ['*.www.example.com', '*.www'],
    ['example.com', '@'],
    ['example.org www.example.com', 'www'],
    ['_ ~^(?<sub>.+)\\.example\\.com$ api.example.com', 'api'],
  ])('%s gives %s', async (names, expected) => {
    const { root } = await openBasic(names)
    await createRecord(root)
    expect(created.map(({ name }) => name)).toEqual([expected])
  })

  test('no record is created when no name belongs to the domain', async () => {
    const { root } = await openBasic('www.example.org notexample.com')
    await openCreateForm(root)
    expect(findAll(field(root, 'Record Name'), 'AInput')[0].props.value).toBeFalsy()
    expect(button(root, 'Create DNS Record').props.disabled).toBe(true)
  })
})

test('the Add Site wizard names a new record the same way', async () => {
  const root = await mount(DNSRecordIntegration, {
    serverNames: ['example.org', '*.example.com'],
  })
  await trigger(findAll(field(root, 'DNS Domain'), 'ASelect')[0], 'onUpdate:value', 1)
  await createRecord(root)
  expect(created.map(({ name }) => name)).toEqual(['*'])
})

test('the Add Site wizard keeps the names in every server block', async () => {
  wizardServers = [
    server('example.org'),
    server('example.org'),
  ]
  const root = await mount(SiteAdd)
  await trigger(button(root, 'Next'), 'onClick')
  await trigger(findAll(field(root, 'DNS Domain'), 'ASelect')[0], 'onUpdate:value', 1)
  await trigger(findAll(field(root, 'DNS Domain'), 'ASelect')[0], 'onChange', 1)
  await selectRecords(root, 'www')

  expect(serverNames()).toEqual(['example.org www.example.com', 'example.org www.example.com'])
})

test('server_name can be edited and removed while a record is linked', async () => {
  const root = await mount(DirectiveEditorItem, {
    index: 0,
    directive: { directive: 'server_name', params: 'www.example.com' },
  }, {
    dnsLinked: ref(true),
  })

  expect(findAll(root, 'AInput')[0].props.readonly).toBeFalsy()
  expect(findAll(root, 'APopconfirm')).toHaveLength(1)
})
