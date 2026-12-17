import { afterEach, describe, expect, jest, mock, test } from 'bun:test'
import { watch } from 'vue'
import loadTranslations, { fetchTranslationCatalog } from '../src/api/translations'
import gettext from '../src/gettext'

Object.assign(globalThis, { watch })

const originalFetch = globalThis.fetch
const fetchMock = mock((_input: unknown) => Promise.resolve({} as Response))

afterEach(() => {
  jest.useRealTimers()
  gettext.current = 'en'
  globalThis.fetch = originalFetch
  fetchMock.mockClear()
})

function useFetch(implementation: (input: unknown) => Promise<unknown>) {
  fetchMock.mockImplementation(implementation as (input: unknown) => Promise<Response>)
  globalThis.fetch = fetchMock as unknown as typeof fetch
  return fetchMock
}

describe('fetchTranslationCatalog', () => {
  test('resolves undefined on a non-OK response', async () => {
    useFetch(() => Promise.resolve({ ok: false }))
    expect(await fetchTranslationCatalog('zh_CN')).toBeUndefined()
  })

  test('resolves undefined when the JSON body is malformed', async () => {
    useFetch(() => Promise.resolve({
      ok: true,
      json: () => Promise.reject(new Error('invalid json')),
    }))
    expect(await fetchTranslationCatalog('zh_CN')).toBeUndefined()
  })

  test('resolves undefined when the JSON body is not a catalog object', async () => {
    for (const body of [null, [], 'text']) {
      useFetch(() => Promise.resolve({
        ok: true,
        json: () => Promise.resolve(body),
      }))
      expect(await fetchTranslationCatalog('zh_CN')).toBeUndefined()
    }
  })

  test('resolves undefined on a network failure', async () => {
    useFetch(() => Promise.reject(new Error('offline')))
    expect(await fetchTranslationCatalog('zh_CN')).toBeUndefined()
  })

  test('returns a valid catalog from a successful request', async () => {
    const calls: string[] = []
    useFetch(input => {
      calls.push(String(input))
      return Promise.resolve({
        ok: true,
        json: () => Promise.resolve({ Add: '添加' }),
      })
    })

    expect(await fetchTranslationCatalog('zh_CN')).toEqual({ Add: '添加' })
    expect(calls[0]).toContain('/translation/zh_CN')
  })

  test('resolves undefined when the request never settles', async () => {
    jest.useFakeTimers()
    useFetch(() => new Promise<Response>(() => undefined))

    const pending = fetchTranslationCatalog('zh_CN')
    jest.advanceTimersByTime(5_001)
    expect(await pending).toBeUndefined()
  })

  test('resolves undefined when a 200 response body never settles', async () => {
    jest.useFakeTimers()
    useFetch(() => Promise.resolve({
      ok: true,
      json: () => new Promise<Record<string, string>>(() => undefined),
    }))

    const pending = fetchTranslationCatalog('zh_CN')
    jest.advanceTimersByTime(5_001)
    expect(await pending).toBeUndefined()
  })

  test('resolves undefined when the body settles only after the deadline', async () => {
    jest.useFakeTimers()
    useFetch(() => Promise.resolve({
      ok: true,
      json: () => new Promise(resolve => setTimeout(resolve, 5_500, { Add: '添加' })),
    }))

    const pending = fetchTranslationCatalog('zh_CN')
    // Let the mock response reach json() before moving the clock.
    await Promise.resolve()
    jest.advanceTimersByTime(5_001)
    // The body settles after the deadline that already won the race.
    jest.advanceTimersByTime(1_000)
    expect(await pending).toBeUndefined()
  })
})

describe('loadTranslations', () => {
  test('never rejects and keeps the current language when the fetch fails', async () => {
    gettext.current = 'zh_CN'
    useFetch(() => Promise.reject(new Error('offline')))

    await expect(loadTranslations({} as never)).resolves.toBeUndefined()
    expect(gettext.current).toBe('zh_CN')
  })

  test('never rejects when the response is not ok', async () => {
    gettext.current = 'zh_CN'
    useFetch(() => Promise.resolve({ ok: false }))

    await expect(loadTranslations({} as never)).resolves.toBeUndefined()
    expect(gettext.current).toBe('zh_CN')
  })

  test('resolves when the catalog request never settles, leaving login navigation free', async () => {
    gettext.current = 'zh_CN'
    jest.useFakeTimers()
    useFetch(() => new Promise<Response>(() => undefined))

    const loading = loadTranslations({} as never)
    jest.advanceTimersByTime(5_001)
    await expect(loading).resolves.toBeUndefined()
    expect(gettext.current).toBe('zh_CN')
  })

  test('resolves when a 200 response body never settles, leaving login navigation free', async () => {
    gettext.current = 'zh_CN'
    jest.useFakeTimers()
    useFetch(() => Promise.resolve({
      ok: true,
      json: () => new Promise<Record<string, string>>(() => undefined),
    }))

    const loading = loadTranslations({} as never)
    jest.advanceTimersByTime(5_001)
    await expect(loading).resolves.toBeUndefined()
    expect(gettext.current).toBe('zh_CN')
  })
})
