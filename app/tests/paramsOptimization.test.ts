import type { Component } from 'vue'
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { compileScript, parse } from '@vue/compiler-sfc'
import { plugin, Transpiler } from 'bun'
import { beforeEach, describe, expect, mock, test } from 'bun:test'
import { createRenderer, h, nextTick, ref } from 'vue'

interface Settings {
  [key: string]: unknown
  proxy_cache: Record<string, unknown>
}

const getPerformance = mock<() => Promise<Settings>>()
const updatePerformance = mock<(params: Settings) => Promise<Settings>>()

// Every payload as it went over the wire: the dialog keeps editing the
// objects it posted.
const posted: Settings[] = []
mock.module('../src/api/ngx', () => ({
  default: {
    get_performance: getPerformance,
    update_performance: (params: Settings) => {
      posted.push(JSON.parse(JSON.stringify(params)))
      return updatePerformance(params)
    },
  },
}))
mock.module('@antdv-next/icons', () => ({
  SettingOutlined: () => null,
}))

// The cache form edits the object it is given, like the real one does through
// its inputs. Every creation is recorded: it reads some fields only then.
const cacheForms: Record<string, unknown>[] = []
mock.module('../src/views/dashboard/components/ParamsOpt/ProxyCacheConfig.vue', () => ({
  default: {
    props: { modelValue: Object },
    setup(props: { modelValue: Record<string, unknown> }) {
      cacheForms.push(props.modelValue)
      return () => null
    },
  },
}))
// The performance form edits the settings object it is given, like the real
// one: its Auto switch sets worker_processes to "auto" and nothing else.
let performanceForm: Record<string, unknown> | undefined
mock.module('../src/views/dashboard/components/ParamsOpt/PerformanceConfig.vue', () => ({
  default: {
    props: { modelValue: Object },
    setup(props: { modelValue: Record<string, unknown> }) {
      return () => {
        performanceForm = props.modelValue
        return null
      }
    },
  },
}))

const message = {
  success: mock(() => {}),
  error: mock(() => {}),
}

Object.assign(globalThis, {
  ref,
  $gettext: (text: string) => text,
  useGlobalApp: () => ({ message }),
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
  parent: FakeNode | null
  children: FakeNode[]
}

function createNode(): FakeNode {
  return { parent: null, children: [] }
}

// A renderer without a DOM: the antdv-next components are replaced below.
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

interface Slots { [name: string]: ((props?: unknown) => unknown) | undefined }

// What the stubs were last rendered with.
let openButton: { onClick: () => Promise<void> }
let modal: { okButtonProps: { loading: boolean, disabled?: boolean }, onOk: () => Promise<void> }
let retryButton: { onClick: () => Promise<void> } | undefined

async function flush() {
  for (let i = 0; i < 5; i++)
    await nextTick()
}

async function mountDialog() {
  const component: Component = (await import(fileURLToPath(new URL(
    '../src/views/dashboard/components/ParamsOptimization.vue',
    import.meta.url,
  )))).default
  const app = createApp({
    render: () => h(component),
  })
  app.config.warnHandler = () => {}
  app.config.globalProperties.$gettext = (text: string) => text
  // Declared props, so the template's kebab-case names arrive in camelCase.
  app.component('AButton', {
    props: { type: String, onClick: Function },
    setup(props: Record<string, unknown>, { slots }: { slots: Slots }) {
      return () => {
        if (props.type === 'link')
          openButton = props as typeof openButton
        else
          retryButton = props as typeof retryButton
        return slots.default?.()
      }
    },
  })
  app.component('AModal', {
    props: { okButtonProps: Object, onOk: Function },
    setup(props: Record<string, unknown>, { slots }: { slots: Slots }) {
      return () => {
        modal = props as typeof modal
        return slots.default?.()
      }
    },
  })
  app.component('AAlert', (_: unknown, { slots }: { slots: Slots }) => slots.action?.())
  app.component('ATabs', (props: { items: { key: string }[] }, { slots }: { slots: Slots }) =>
    props.items.map(item => slots.contentRender?.({ item })))
  app.mount(createNode())
  await flush()
  return app
}

async function open() {
  await openButton.onClick()
  await flush()
}

async function pressOK() {
  // The real button ignores a click while it is disabled or loading.
  if (!modal.okButtonProps.disabled && !modal.okButtonProps.loading)
    await modal.onOk()
  await flush()
}

function cacheSettings(zone: string, extra: Record<string, unknown> = {}) {
  return {
    enabled: true,
    path: `/var/cache/nginx/${zone}`,
    levels: '1:2',
    use_temp_path: 'off',
    keys_zone: `${zone}:1m`,
    inactive: '10m',
    max_size: '5g',
    loader_files: '200',
    loaded_zone: zone,
    ...extra,
  }
}

// What the server reads for a file without a cache, and fills in for the
// options a proxy_cache_path does not set.
const defaultCache = {
  enabled: false,
  path: '/var/cache/nginx/proxy_cache',
  levels: '1:2',
  use_temp_path: 'off',
  keys_zone: 'proxy_cache:10m',
  inactive: '60m',
  max_size: '1g',
}

function settings(proxyCache: Record<string, unknown> = cacheSettings('one')): Settings {
  return {
    worker_processes: 8,
    worker_connections: 4096,
    process_mode: 'manual',
    keepalive_timeout: '65s',
    gzip: 'on',
    gzip_min_length: 1,
    gzip_comp_level: 1,
    client_max_body_size: '200m',
    server_names_hash_bucket_size: '64',
    client_header_buffer_size: '1k',
    client_body_buffer_size: '8k',
    proxy_cache: proxyCache,
  }
}

function postedCaches() {
  return posted.map(params => params.proxy_cache)
}

async function quietly(action: () => Promise<void>) {
  const errorLog = console.error
  console.error = () => {}
  try {
    await action()
  }
  finally {
    console.error = errorLog
  }
}

beforeEach(() => {
  getPerformance.mockReset()
  updatePerformance.mockReset()
  posted.length = 0
  message.success.mockClear()
  message.error.mockClear()
  cacheForms.length = 0
  retryButton = undefined
  performanceForm = undefined
})

describe('performance settings dialog', () => {
  test('a second save names the cache the first one wrote', async () => {
    getPerformance.mockResolvedValue(settings())
    updatePerformance.mockResolvedValue(settings({ ...defaultCache, enabled: true }))
    const app = await mountDialog()
    await open()

    for (const zone of ['a', 'b']) {
      const form = cacheForms.at(-1)!
      form.path = `/var/cache/nginx/${zone}`
      form.keys_zone = `${zone}:1m`
      await pressOK()
    }

    const [first, second] = postedCaches()
    expect(first).toMatchObject({ keys_zone: 'a:1m', loaded_zone: 'one' })
    // With "one" here, a zone that is gone by now, the server cannot tell
    // which cache is meant and adds b next to a.
    expect(second).toMatchObject({ keys_zone: 'b:1m', loaded_zone: 'a' })
    expect(message.success).toHaveBeenCalledTimes(2)
    app.unmount()
  })

  test('a save that writes no cache keeps the zone the settings belong to', async () => {
    // The server writes no proxy_cache_path without a path or a zone.
    getPerformance.mockResolvedValue(settings())
    updatePerformance.mockResolvedValue(settings())
    const app = await mountDialog()
    await open()

    const form = cacheForms.at(-1)!
    form.keys_zone = 'a:1m'
    form.path = ''
    await pressOK()
    form.path = '/var/cache/nginx/x'
    form.keys_zone = ''
    await pressOK()
    form.keys_zone = 'a:1m'
    await pressOK()

    expect(postedCaches().map(cache => cache.loaded_zone)).toEqual(['one', 'one', 'one'])
    app.unmount()
  })

  test('a later save keeps the cache options the user cleared', async () => {
    getPerformance.mockResolvedValue(settings())
    // The answer reads the cleared options as their defaults.
    updatePerformance.mockResolvedValue(settings(cacheSettings('one', { inactive: '60m', max_size: '1g' })))
    const app = await mountDialog()
    await open()

    const form = cacheForms.at(-1)!
    form.inactive = ''
    form.max_size = ''
    await pressOK()
    performanceForm!.gzip = 'off'
    await pressOK()

    const [, second] = postedCaches()
    expect(second).toMatchObject({
      inactive: '',
      max_size: '',
      loader_files: '200',
      loaded_zone: 'one',
    })
    expect(posted[1].gzip).toBe('off')
    app.unmount()
  })

  test('a cache switched off and on again comes back as it was', async () => {
    getPerformance.mockResolvedValue(settings())
    // A file without a cache reads as the default one.
    updatePerformance.mockResolvedValue(settings(defaultCache))
    const app = await mountDialog()
    await open()

    const form = cacheForms.at(-1)!
    form.enabled = false
    await pressOK()
    form.enabled = true
    await pressOK()

    const [off, on] = postedCaches()
    expect(off).toMatchObject({ enabled: false, loaded_zone: 'one' })
    expect(on).toMatchObject({
      enabled: true,
      path: '/var/cache/nginx/one',
      keys_zone: 'one:1m',
      max_size: '5g',
      loader_files: '200',
      loaded_zone: 'one',
    })
    app.unmount()
  })

  test('switching off the first of two caches leaves the other alone', async () => {
    getPerformance.mockResolvedValue(settings())
    // The other cache is the first one in the file now.
    updatePerformance.mockResolvedValue(settings(cacheSettings('two')))
    const app = await mountDialog()
    await open()

    cacheForms.at(-1)!.enabled = false
    await pressOK()
    performanceForm!.gzip = 'off'
    await pressOK()

    const [, second] = postedCaches()
    expect(second).toMatchObject({ enabled: false, keys_zone: 'one:1m', loaded_zone: 'one' })
    app.unmount()
  })

  test('a failed save keeps the edits and the zone they belong to', async () => {
    getPerformance.mockResolvedValue(settings())
    updatePerformance.mockRejectedValue(new Error('nginx -t failed'))
    const app = await mountDialog()
    await open()
    cacheForms.at(-1)!.keys_zone = 'a:1m'
    await quietly(async () => {
      await pressOK()
      await pressOK()
    })

    expect(posted).toHaveLength(2)
    expect(postedCaches()[1]).toMatchObject({ keys_zone: 'a:1m', loaded_zone: 'one' })
    expect(modal.okButtonProps.disabled).toBe(false)
    app.unmount()
  })

  test('the cache form is created again when the settings load again', async () => {
    getPerformance.mockResolvedValueOnce(settings())
    const app = await mountDialog()
    await open()
    const before = cacheForms.length

    getPerformance.mockResolvedValueOnce(settings(cacheSettings('two')))
    await open()

    expect(cacheForms.length).toBe(before + 1)
    expect(cacheForms.at(-1)).toMatchObject({ keys_zone: 'two:1m', loaded_zone: 'two' })
    app.unmount()
  })

  test('settings that failed to load cannot be saved until they load', async () => {
    // nginx.conf does not parse when the dialog opens and is repaired later.
    getPerformance.mockRejectedValueOnce(new Error('failed to parse nginx.conf'))
    const app = await mountDialog()
    await quietly(open)

    expect(message.error).toHaveBeenCalledTimes(1)
    expect(modal.okButtonProps.disabled).toBe(true)
    await pressOK()
    await modal.onOk()
    await flush()
    expect(updatePerformance).not.toHaveBeenCalled()

    getPerformance.mockResolvedValue(settings())
    expect(retryButton).toBeDefined()
    await retryButton!.onClick()
    await flush()

    expect(modal.okButtonProps.disabled).toBe(false)
    updatePerformance.mockResolvedValue(settings())
    await pressOK()
    expect(posted).toHaveLength(1)
    expect(posted[0]).toMatchObject({
      worker_processes: '8',
      gzip: 'on',
      client_max_body_size: '200m',
    })
    app.unmount()
  })

  test('reopening on a file that no longer loads cannot save the earlier settings', async () => {
    getPerformance.mockResolvedValueOnce(settings())
    const app = await mountDialog()
    await open()
    expect(modal.okButtonProps.disabled).toBe(false)

    getPerformance.mockRejectedValueOnce(new Error('failed to parse nginx.conf'))
    await quietly(open)

    expect(modal.okButtonProps.disabled).toBe(true)
    await modal.onOk()
    await flush()
    expect(updatePerformance).not.toHaveBeenCalled()
    app.unmount()
  })

  test('the worker processes switch still works after a save', async () => {
    // nginx answers "auto" with the number of CPUs.
    getPerformance.mockResolvedValue(settings())
    updatePerformance.mockImplementation(async params => ({
      ...settings(),
      ...(params.worker_processes === 'auto'
        ? { worker_processes: 10, process_mode: 'auto' }
        : {
            worker_processes: Number(params.worker_processes),
            process_mode: 'manual',
          }),
    }))
    const app = await mountDialog()
    await open()

    // Auto, saved, then manual with 4.
    performanceForm!.worker_processes = 'auto'
    await pressOK()
    performanceForm!.worker_processes = '4'
    await pressOK()

    expect(posted.map(params => params.worker_processes)).toEqual(['auto', '4'])
    app.unmount()
  })

  test('saving is not possible while the settings load', async () => {
    let resolve!: (value: Settings) => void
    getPerformance.mockReturnValue(new Promise(r => resolve = r))
    const app = await mountDialog()
    const opening = openButton.onClick()
    await flush()

    expect(modal.okButtonProps.disabled).toBe(true)
    await modal.onOk()
    expect(updatePerformance).not.toHaveBeenCalled()

    resolve(settings())
    await opening
    await flush()
    expect(modal.okButtonProps.disabled).toBe(false)
    app.unmount()
  })
})
