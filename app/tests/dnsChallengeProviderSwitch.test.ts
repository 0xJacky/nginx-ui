import type { Component } from 'vue'
import type { DNSProvider } from '@/api/auto_cert'
import { readFileSync } from 'node:fs'
import { compileScript, parse } from '@vue/compiler-sfc'
import { plugin, Transpiler } from 'bun'
import { afterEach, expect, mock, test } from 'bun:test'
import * as vue from 'vue'

// Mounts the real DNS credential form to see what a save would send after the
// user chose another provider. Only the API and the UI components are replaced.

const { createRenderer, h, nextTick, reactive, ref } = vue

const providers: DNSProvider[] = [
  { name: 'Old', code: 'old' },
  { name: 'New', code: 'new' },
] as DNSProvider[]
const forms: Record<string, DNSProvider['form']> = {
  old: {
    fields: [
      {
        key: 'OLD_TOKEN',
        label: 'Token',
        group: 'credential',
        secret: true,
      },
      { key: 'OLD_TTL', label: 'TTL', group: 'setting' },
    ],
  },
  new: {
    fields: [
      {
        key: 'NEW_TOKEN',
        label: 'Token',
        group: 'credential',
        secret: true,
      },
    ],
  },
}

Object.assign(globalThis, {
  ...vue,
  $gettext: (text: string) => text,
})

mock.module('@antdv-next/icons', () => ({ ExportOutlined: 'i', RightOutlined: 'i' }))
mock.module('@/components/Dns01PluginNotice', () => ({ default: 'Dns01PluginNotice' }))
mock.module('@/components/PluginSlot', () => ({ default: 'PluginSlot' }))
mock.module('@/composables/useDns01Plugin', () => ({
  useDns01Plugin: () => ({
    state: ref('available'),
  }),
}))
mock.module('@/api/auto_cert', () => ({
  default: {
    get_dns_providers: async () => providers.map(provider => ({ ...provider })),
    get_dns_provider: async (code: string) => ({
      ...providers.find(provider => provider.code === code),
      form: forms[code],
    }),
  },
}))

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

const DNSChallenge: Component = (await import('../src/views/dns/components/DNSChallenge.vue')).default

interface FakeNode {
  style: Record<string, string>
  parent: FakeNode | null
  children: FakeNode[]
}

function createNode(): FakeNode {
  return { style: {}, parent: null, children: [] }
}

// A renderer without a DOM. Vue walks the siblings, so the tree has to be real.
const { createApp } = createRenderer<FakeNode, FakeNode>({
  createElement: createNode,
  createText: createNode,
  createComment: createNode,
  setText() {},
  setElementText() {},
  patchProp() {},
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
afterEach(() => unmount())

async function flush() {
  for (let round = 0; round < 5; round++) {
    await nextTick()
    await new Promise(resolve => setTimeout(resolve))
  }
}

test('choosing another provider leaves the stored values behind', async () => {
  const data = reactive({
    code: 'old',
    provider: 'Old',
    provider_code: 'old',
    configuration: {
      credentials: { OLD_TOKEN: 'secret' } as Record<string, string>,
      additional: { OLD_TTL: '60' } as Record<string, string>,
    },
  })
  const app = createApp({
    render: () => h(DNSChallenge, { data }),
  })
  app.config.warnHandler = () => {}
  app.config.globalProperties.$gettext = (text: string) => text
  app.mount(createNode())
  unmount = () => app.unmount()
  await flush()
  // Opening the editor changes nothing.
  expect(data.configuration).toEqual({
    credentials: { OLD_TOKEN: 'secret' },
    additional: { OLD_TTL: '60' },
  })

  data.code = 'new'
  await flush()
  expect(data.provider_code).toBe('new')
  expect(data.configuration).toEqual({ credentials: {}, additional: {} })

  data.code = 'old'
  await flush()
  expect(data.configuration).toEqual({
    credentials: { OLD_TOKEN: 'secret' },
    additional: { OLD_TTL: '60' },
  })
})
