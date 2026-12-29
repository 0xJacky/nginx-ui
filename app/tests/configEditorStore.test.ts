import type { NgxConfig } from '@/api/ngx'
import type { Site } from '@/api/site'
import type { Stream } from '@/api/stream'
import { afterAll, beforeEach, describe, expect, mock, spyOn, test } from 'bun:test'
import { createPinia, defineStore, setActivePinia, storeToRefs } from 'pinia'
import { computed, nextTick, ref } from 'vue'

Object.assign(globalThis, {
  computed,
  defineStore,
  nextTick,
  ref,
  storeToRefs,
  $gettext: (text: string) => text,
})

interface PendingRequest<T> {
  name: string
  resolve: (value: T) => void
}

const pendingSites: PendingRequest<Site>[] = []
const pendingStreams: PendingRequest<Stream>[] = []

function enqueue<T>(queue: PendingRequest<T>[], name: string) {
  return new Promise<T>(resolve => {
    queue.push({
      name: decodeURIComponent(name),
      resolve,
    })
  })
}

function release<T>(queue: PendingRequest<T>[], name: string, value: T) {
  const index = queue.findIndex(request => request.name === name)
  if (index < 0)
    throw new Error(`no pending request for ${name}`)
  queue.splice(index, 1)[0].resolve(value)
}

const updateSite = mock(async (): Promise<Site> => ({} as Site))
const updateStream = mock(async (): Promise<Stream> => ({} as Stream))

// Only the entity APIs are mocked; mock.module is process wide, so anything the
// other test files also import has to stay untouched.
mock.module('../src/api/site', () => ({
  default: {
    getItem: (name: string) => enqueue(pendingSites, name),
    updateItem: () => updateSite(),
  },
}))
mock.module('../src/api/stream', () => ({
  default: {
    getItem: (name: string) => enqueue(pendingStreams, name),
    updateItem: () => updateStream(),
  },
}))

const ngxConfigModule = await import('../src/components/NgxConfigEditor/store')
mock.module('../src/components/NgxConfigEditor', () => ngxConfigModule)

// Methods of the shared API object are replaced per test, for the same reason.
const { default: ngx } = await import('../src/api/ngx')
const { default: config } = await import('../src/api/config')
const { useSiteEditorStore } = await import('../src/views/site/site_edit/components/SiteEditor/store')
const { useStreamEditorStore } = await import('../src/views/stream/store')

function tokenized(name: string): NgxConfig {
  return {
    name,
    servers: [
      {
        directives: [
          { directive: 'server_name', params: name },
        ],
        locations: [],
      },
    ],
    upstreams: [],
  }
}

function siteResponse(name: string, advanced = false): Site {
  return {
    name,
    config: `# ${name}`,
    filepath: `/etc/nginx/sites-available/${name}`,
    advanced,
    tokenized: tokenized(name),
  } as Site
}

function streamResponse(name: string, advanced = false): Stream {
  return {
    name,
    config: `# ${name}`,
    filepath: `/etc/nginx/streams-available/${name}`,
    advanced,
    tokenized: tokenized(name),
  } as Stream
}

beforeEach(() => {
  setActivePinia(createPinia())
  pendingSites.length = 0
  pendingStreams.length = 0
})

describe('site editor store', () => {
  test('clears the previous site before the next one arrives', async () => {
    const store = useSiteEditorStore()

    const first = store.init('a.conf')
    await nextTick()
    release(pendingSites, 'a.conf', siteResponse('a.conf', true))
    await first

    expect(store.advanceMode).toBe(true)
    expect(store.configText).toBe('# a.conf')

    const second = store.init('b.conf')
    // The switch must take effect synchronously, before the response lands.
    expect(store.advanceMode).toBe(false)
    expect(store.configText).toBe('')
    expect(store.data.name).toBeUndefined()
    expect(store.filepath).toBe('')

    await nextTick()
    release(pendingSites, 'b.conf', siteResponse('b.conf'))
    await second

    expect(store.data.name).toBe('b.conf')
    expect(store.name).toBe('b.conf')
    expect(store.advanceMode).toBe(false)
    expect(store.loading).toBe(false)
  })

  test('drops a response for the site the operator already left', async () => {
    const store = useSiteEditorStore()

    const first = store.init('a.conf')
    await nextTick()
    const second = store.init('b.conf')
    await nextTick()

    release(pendingSites, 'b.conf', siteResponse('b.conf'))
    await second
    release(pendingSites, 'a.conf', siteResponse('a.conf', true))
    await first

    expect(store.data.name).toBe('b.conf')
    expect(store.name).toBe('b.conf')
    expect(store.configText).toBe('# b.conf')
    expect(store.advanceMode).toBe(false)
    expect(store.loading).toBe(false)
  })
})

describe('stream editor store', () => {
  test('clears the previous stream before the next one arrives', async () => {
    const store = useStreamEditorStore()

    const first = store.init('a.conf')
    await nextTick()
    release(pendingStreams, 'a.conf', streamResponse('a.conf', true))
    await first

    expect(store.advanceMode).toBe(true)

    const second = store.init('b.conf')
    expect(store.advanceMode).toBe(false)
    expect(store.configText).toBe('')
    expect(store.filepath).toBe('')

    await nextTick()
    release(pendingStreams, 'b.conf', streamResponse('b.conf'))
    await second

    expect(store.data.name).toBe('b.conf')
    expect(store.advanceMode).toBe(false)
    expect(store.loading).toBe(false)
  })

  test('drops a response for the stream the operator already left', async () => {
    const store = useStreamEditorStore()

    const first = store.init('a.conf')
    await nextTick()
    const second = store.init('b.conf')
    await nextTick()

    release(pendingStreams, 'b.conf', streamResponse('b.conf'))
    await second
    release(pendingStreams, 'a.conf', streamResponse('a.conf', true))
    await first

    expect(store.data.name).toBe('b.conf')
    expect(store.name).toBe('b.conf')
    expect(store.configText).toBe('# b.conf')
    expect(store.advanceMode).toBe(false)
  })
})

const tokenize = spyOn(ngx, 'tokenize_config')
afterAll(() => {
  tokenize.mockRestore()
})

// Basic mode saves the structured form, so a version restored from the history
// has to reach it and not only the text.
describe.each([
  {
    kind: 'site',
    useStore: useSiteEditorStore,
    pending: pendingSites,
    response: siteResponse,
  },
  {
    kind: 'stream',
    useStore: useStreamEditorStore,
    pending: pendingStreams,
    response: streamResponse,
  },
])('restoring a version in the $kind editor', ({ useStore, pending, response }) => {
  async function open(name: string, advanced = false) {
    const store = useStore()
    const opened = store.init(name)
    await nextTick()
    release(pending as PendingRequest<Site | Stream>[], name, response(name, advanced))
    await opened
    return store
  }

  beforeEach(() => {
    tokenize.mockReset()
  })

  test('basic mode shows and saves the restored version', async () => {
    const store = await open('a.conf')
    // The parser is only given the text, so it does not know the name.
    tokenize.mockResolvedValue({
      ...tokenized('restored.example'),
      name: '',
    })

    await store.restoreContent('# restored')

    expect(tokenize).toHaveBeenCalledWith('# restored')
    expect(store.ngxConfig.servers[0].directives?.[0].params).toBe('restored.example')
    expect(store.ngxConfig.name).toBe('a.conf')
    expect(store.name).toBe('a.conf')
    expect(store.configText).toBe('# restored')
  })

  test('advanced mode only needs the text', async () => {
    const store = await open('a.conf', true)
    await store.restoreContent('# restored')
    expect(tokenize).not.toHaveBeenCalled()
    expect(store.configText).toBe('# restored')
  })

  test('a version that cannot be parsed leaves the editor alone', async () => {
    const store = await open('a.conf')
    tokenize.mockRejectedValue(new Error('unexpected end of file'))
    await expect(store.restoreContent('server {')).rejects.toThrow('unexpected end of file')
    expect(store.configText).toBe('# a.conf')
    expect(store.ngxConfig.servers[0].directives?.[0].params).toBe('a.conf')
  })

  test('a late answer does not land in the next configuration', async () => {
    const store = await open('a.conf')
    const { promise, resolve } = Promise.withResolvers<NgxConfig>()
    tokenize.mockReturnValue(promise)
    const restored = store.restoreContent('# restored')
    await open('b.conf')
    resolve(tokenized('restored.example'))
    await restored
    expect(store.configText).toBe('# b.conf')
    expect(store.ngxConfig.servers[0].directives?.[0].params).toBe('b.conf')
  })
})

describe.each([
  {
    kind: 'site',
    useStore: useSiteEditorStore,
    pending: pendingSites,
    response: siteResponse,
    update: updateSite,
  },
  {
    kind: 'stream',
    useStore: useStreamEditorStore,
    pending: pendingStreams,
    response: streamResponse,
    update: updateStream,
  },
])('a $kind that could not be saved', ({ useStore, pending, response, update }) => {
  test('is reported to the caller and keeps the changes', async () => {
    const store = useStore()
    const opened = store.init('a.conf')
    await nextTick()
    release(pending as PendingRequest<Site | Stream>[], 'a.conf', response('a.conf', true))
    await opened
    // The file still holds the version from before the changes.
    const getConfig = spyOn(config, 'getItem').mockResolvedValue({ content: '# a.conf' } as never)
    const consoleError = spyOn(console, 'error').mockImplementation(() => {})
    store.configText = '# my changes'

    update.mockRejectedValueOnce(new Error('nginx test failed'))
    await expect(store.save()).rejects.toThrow('nginx test failed')
    await new Promise(resolve => setTimeout(resolve))
    expect(store.configText).toBe('# my changes')
    expect(store.parseErrorStatus).toBe(true)
    expect(store.parseErrorMessage).toContain('nginx test failed')
    expect(store.saving).toBe(false)
    expect(getConfig).not.toHaveBeenCalled()

    update.mockResolvedValueOnce(response('a.conf', true) as never)
    await store.save()
    expect(store.parseErrorStatus).toBe(false)
    getConfig.mockRestore()
    consoleError.mockRestore()
  })
})
