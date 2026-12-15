import { afterEach, beforeEach, describe, expect, test } from 'bun:test'
import { coreHttpFor } from '../src/plugin/coreHttp'

type CoreHttp = Parameters<typeof coreHttpFor>[2]

const calls: string[] = []

const client = {
  get: async (url: string) => {
    calls.push(`get ${url}`)
    return 'get'
  },
  post: async (url: string) => {
    calls.push(`post ${url}`)
    return 'post'
  },
  put: async (url: string) => {
    calls.push(`put ${url}`)
    return 'put'
  },
  delete: async (url: string) => {
    calls.push(`delete ${url}`)
    return 'delete'
  },
  patch: async (url: string) => {
    calls.push(`patch ${url}`)
    return 'patch'
  },
} as CoreHttp

const warn = console.warn
let warnings: unknown[] = []

beforeEach(() => {
  calls.length = 0
  warnings = []
  console.warn = (...args: unknown[]) => warnings.push(args[0])
})

afterEach(() => {
  console.warn = warn
})

async function expectEveryMethodRejected(coreHttp: CoreHttp) {
  await expect(coreHttp.get('/a')).rejects.toThrow('core_api')
  await expect(coreHttp.post('/b', {})).rejects.toThrow('core_api')
  await expect(coreHttp.put('/c', {})).rejects.toThrow('core_api')
  await expect(coreHttp.delete('/d')).rejects.toThrow('core_api')
  await expect(coreHttp.patch('/e', {})).rejects.toThrow('core_api')
}

describe('coreHttpFor', () => {
  test('hands the host client to a plugin with core_api', async () => {
    const coreHttp = coreHttpFor('com.example.demo', ['kv', 'core_api'], client)
    expect(coreHttp).toBe(client)

    await coreHttp.get('/settings')
    expect(calls).toEqual(['get /settings'])
    expect(warnings).toHaveLength(0)
  })

  test('rejects every call of a plugin without core_api', async () => {
    for (const permissions of [
      ['kv', 'network'],
      [],
      undefined,
    ]) {
      const coreHttp = coreHttpFor('com.example.demo', permissions, client)
      expect(coreHttp).not.toBe(client)
      await expectEveryMethodRejected(coreHttp)
    }

    expect(calls).toHaveLength(0)
    // One warning per plugin registry, however often the bundle calls.
    expect(warnings).toHaveLength(3)
    expect(String(warnings[0])).toContain('com.example.demo')
    expect(String(warnings[0])).toContain('core_api')
  })
})

describe('coreHttpFor DNS credential shim', () => {
  const summaries = [
    { id: 1, name: 'cf', code: 'cloudflare' },
  ]
  const options = {
    listDnsCredentials: async () => summaries,
  }

  test('answers the DNS credential list of a plugin without core_api', async () => {
    const coreHttp = coreHttpFor('com.nginxui.dns01', ['network'], client, options)

    for (const url of [
      '/dns_credentials',
      'dns_credentials',
      './dns_credentials',
      '/dns_credentials?page=1',
    ]) {
      expect(await coreHttp.get(url, {
        params: { page: 1 },
      })).toEqual({ data: summaries })
    }

    // No pagination, so a paging loop stops after the first page.
    expect(await coreHttp.get('/dns_credentials')).not.toHaveProperty('pagination')
    expect(calls).toHaveLength(0)
  })

  test('still rejects every other call', async () => {
    const coreHttp = coreHttpFor('com.nginxui.dns01', ['network'], client, options)

    await expect(coreHttp.get('/dns_credentials/1')).rejects.toThrow('core_api')
    await expect(coreHttp.get('/settings')).rejects.toThrow('core_api')
    await expect(coreHttp.post('/dns_credentials', {})).rejects.toThrow('core_api')
    await expect(coreHttp.put('/dns_credentials', {})).rejects.toThrow('core_api')
    await expect(coreHttp.patch('/dns_credentials', {})).rejects.toThrow('core_api')
    await expect(coreHttp.delete('/dns_credentials')).rejects.toThrow('core_api')
    expect(calls).toHaveLength(0)
  })
})

test('no deprecated shared HTTP wrapper or enforcement switch remains', async () => {
  const module = await import('../src/plugin/coreHttp') as Record<string, unknown>

  expect(module.deprecatedSharedHttp).toBeUndefined()
  expect(module.ENFORCE_CORE_API).toBeUndefined()
})
