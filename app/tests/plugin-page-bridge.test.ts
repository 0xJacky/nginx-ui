import { describe, expect, test } from 'bun:test'
import {
  buildPageHttpRejection,
  isPluginResponseUrl,
  isResponseFromPlugin,
  PAGE_HTTP_MESSAGE,
  parsePageHttpRequest,
  resolvePluginHttpUrl,
} from '../src/plugin/pageBridge'

const BASE = 'https://ui.example.com/app/'

const PLUGIN_URL = 'https://ui.example.com/app/api/plugins/com.example.demo/http/'

function message(overrides: Record<string, unknown> = {}) {
  return {
    type: PAGE_HTTP_MESSAGE,
    id: 'com.example.demo',
    method: 'GET',
    path: '/status?x=1',
    ...overrides,
  }
}

/**
 * Every path here must be refused. The exact reported bypass is the first
 * one: nginx decodes `%2f` and resolves the dot segments, so the request would
 * leave the plugin endpoints and reach `/api/users` with the host headers.
 */
const REJECTED_PATHS = [
  '/..%2f..%2f..%2fusers',
  '/..%2F..%2F..%2Fusers',
  '/..%5c..%5c..%5cusers',
  '/..%5C..%5Cusers',
  '/..%252f..%252f..%252fusers',
  '/%2e%2e%2f%2e%2e%2f%2e%2e%2fusers',
  '/%2e%2e/%2e%2e/users',
  '/.%2e/%2e%2e/users',
  '/%2e./%2e%2e/users',
  '/%252e%252e/%252e%252e/users',
  '/%252f%252fevil',
  '/%25%2F%2Fevil',
  '/%25252fusers',
  '/%35%63users',
  '/a%2fb',
  '/a%5Cb',
  '/%255cusers',
  '/a/../b',
  '/../users',
  '/a/../../settings',
  '/../../../../etc/passwd',
  '/status%0d%0aX-Injected:%20yes',
  '/%00users',
  '/status%7f',
  '/%C2%80users',
  '/%C0%AFusers',
  '/%E0%80%AFusers',
  '/%F0%80%80%AFusers',
  '/%ED%A0%80users',
  '/bad%escape',
  '/bad%2',
  '/%u2215users',
  '/status#fragment',
  '/status?x=1#fragment',
  '//evil.example/path',
  '/%2f%2fevil',
  'https://evil',
  '/a\\b',
  '/a\nb',
  '/a\u0000b',
  `/${'a'.repeat(2048)}`,
  // The URL parser strips these spaces, which turns the segment into `..`.
  '/a/.. ',
  '/a/..   ',
  '/a/.. ?x=1',
  ' /status',
  '/status ',
  '/status\u00A0',
  '/status\u3000',
]

/** Paths that are legitimate data and must survive validation unchanged. */
const ACCEPTED_PATHS = [
  '/',
  '/status?x=1',
  '/files/report%20(final).pdf',
  '/unicode/%E4%B8%AD%E6%96%87',
  '/search?q=a%2Fb',
  '/search?url=http://example.com',
  '/percent%25',
  '/hash%23tag',
  '/question%3Fmark',
  '/file%2Ename',
  '/a%2Bb',
  // U+FF0F FULLWIDTH SOLIDUS: a slash lookalike that is not a path separator.
  '/%EF%BC%8F/%EF%BC%8F',
  '/deep/path',
  // Inner spaces are data and stay encoded in the resolved URL.
  '/files/report (final).pdf',
]

describe('parsePageHttpRequest', () => {
  test('accepts a GET with a query and the root path', () => {
    expect(parsePageHttpRequest(message())).toStrictEqual({
      id: 'com.example.demo',
      method: 'GET',
      path: '/status?x=1',
      body: undefined,
    })
    expect(parsePageHttpRequest(message({ path: '/' }))?.path).toBe('/')
    expect(parsePageHttpRequest(message({ method: 'DELETE', id: 12 }))).toStrictEqual({
      id: 12,
      method: 'DELETE',
      path: '/status?x=1',
      body: undefined,
    })
  })

  test('accepts every allowed method', () => {
    for (const method of [
      'GET',
      'HEAD',
      'POST',
      'PUT',
      'PATCH',
      'DELETE',
    ])
      expect(parsePageHttpRequest(message({ method }))?.method).toBe(method)
  })

  test('accepts the legitimate escape vectors unchanged', () => {
    for (const path of ACCEPTED_PATHS)
      expect(parsePageHttpRequest(message({ path }))?.path).toBe(path)
  })

  test('rejects the encoded traversal and its variants', () => {
    for (const path of REJECTED_PATHS)
      expect(parsePageHttpRequest(message({ path }))).toBeUndefined()
  })

  test('rejects anything but an exact nginx-ui:http message', () => {
    const invalid = [
      undefined,
      null,
      'nginx-ui:http',
      {},
      message({ type: 'nginx-ui:token' }),
      message({ type: 'Nginx-UI:http' }),
      message({ id: '' }),
      message({
        id: 'x'.repeat(65),
      }),
      message({ id: Number.NaN }),
      message({ id: Number.POSITIVE_INFINITY }),
      message({ id: Number.NEGATIVE_INFINITY }),
      message({ method: 'CONNECT' }),
      message({ method: 'TRACE' }),
      message({ method: 'get' }),
      message({ method: 'OPTIONS' }),
      message({ path: 'status' }),
      message({ path: '' }),
    ]

    for (const data of invalid)
      expect(parsePageHttpRequest(data)).toBeUndefined()
  })
})

describe('buildPageHttpRejection', () => {
  test('answers the exact traversal with ok:false and the refused path reason', () => {
    const data = message({ path: '/..%2f..%2f..%2fusers' })
    expect(parsePageHttpRequest(data)).toBeUndefined()
    expect(buildPageHttpRejection(data)).toStrictEqual({
      type: PAGE_HTTP_MESSAGE,
      id: 'com.example.demo',
      ok: false,
      error: 'The path is outside the plugin HTTP endpoints.',
    })
  })

  test('answers every rejected path, so a waiting page settles', () => {
    for (const path of REJECTED_PATHS) {
      const reply = buildPageHttpRejection(message({ path }))
      expect(reply?.ok).toBe(false)
      expect(reply?.id).toBe('com.example.demo')
      expect(reply?.error).toBe('The path is outside the plugin HTTP endpoints.')
    }
  })

  test('answers a refused method with the method reason', () => {
    expect(buildPageHttpRejection(message({ method: 'CONNECT' }))).toStrictEqual({
      type: PAGE_HTTP_MESSAGE,
      id: 'com.example.demo',
      ok: false,
      error: 'The method is not allowed.',
    })
  })

  test('keeps a numeric id', () => {
    expect(buildPageHttpRejection(message({ id: 12, path: '/../users' }))?.id).toBe(12)
  })

  test('ignores a message without a usable id or without the http type', () => {
    for (const data of [
      undefined,
      null,
      'nginx-ui:http',
      {},
      message({ type: 'nginx-ui:token' }),
      message({ type: 'Nginx-UI:http' }),
      message({ id: '' }),
      message({
        id: 'x'.repeat(65),
      }),
      message({ id: Number.NaN }),
      message({ id: Number.POSITIVE_INFINITY }),
    ])
      expect(buildPageHttpRejection(data)).toBeUndefined()
  })
})

describe('isPluginResponseUrl', () => {
  const BASE_URL = 'https://ui.example.com/app/api/plugins/com.example.demo/http/'

  test('allows a missing response URL', () => {
    expect(isPluginResponseUrl(undefined, BASE_URL)).toBe(true)
    expect(isPluginResponseUrl('', BASE_URL)).toBe(true)
  })

  test('allows a final URL under the plugin prefix', () => {
    expect(isPluginResponseUrl(`${BASE_URL}status`, BASE_URL)).toBe(true)
    expect(isPluginResponseUrl(`${BASE_URL}next?x=1`, BASE_URL)).toBe(true)
  })

  test('refuses a final URL outside the plugin prefix', () => {
    expect(isPluginResponseUrl('https://ui.example.com/app/api/users', BASE_URL)).toBe(false)
    expect(isPluginResponseUrl('https://ui.example.com/app/api/plugins/other/http/x', BASE_URL)).toBe(false)
    expect(isPluginResponseUrl(`${BASE_URL.replace(/\/$/, '')}-other`, BASE_URL)).toBe(false)
  })

  test('refuses another origin and an unparsable URL', () => {
    expect(isPluginResponseUrl(`${BASE_URL}status`.replace('ui.example.com', 'evil.example.com'), BASE_URL)).toBe(false)
    expect(isPluginResponseUrl('/app/api/plugins/com.example.demo/http/status', BASE_URL)).toBe(false)
    expect(isPluginResponseUrl(`${BASE_URL}status`, '')).toBe(false)
  })
})

describe('isResponseFromPlugin', () => {
  const BASE_URL = 'https://ui.example.com/app/api/plugins/com.example.demo/http/'

  test('refuses a failed response whose final URL left the plugin prefix', () => {
    expect(isResponseFromPlugin(
      {
        request: { responseURL: 'https://ui.example.com/app/api/users' },
      },
      BASE_URL,
    )).toBe(false)
    expect(isResponseFromPlugin(
      {
        request: { responseURL: 'https://ui.example.com/app/api/plugins/other/http/x' },
      },
      BASE_URL,
    )).toBe(false)
  })

  test('accepts a response that stayed under the plugin prefix', () => {
    expect(isResponseFromPlugin({
      request: { responseURL: `${BASE_URL}status` },
    }, BASE_URL)).toBe(true)
    expect(isResponseFromPlugin({
      request: { responseURL: `${BASE_URL}next?x=1` },
    }, BASE_URL)).toBe(true)
  })

  test('accepts a missing response or response URL', () => {
    expect(isResponseFromPlugin(undefined, BASE_URL)).toBe(true)
    expect(isResponseFromPlugin({}, BASE_URL)).toBe(true)
    expect(isResponseFromPlugin({ request: {} }, BASE_URL)).toBe(true)
  })

  test('refuses an unparsable final URL', () => {
    expect(isResponseFromPlugin({
      request: { responseURL: '/app/api/users' },
    }, BASE_URL)).toBe(false)
  })
})

describe('resolvePluginHttpUrl', () => {
  test('resolves a path under the plugin HTTP endpoints', () => {
    expect(resolvePluginHttpUrl('com.example.demo', '/status?x=1', BASE))
      .toBe(`${PLUGIN_URL}status?x=1`)
    expect(resolvePluginHttpUrl('com.example.demo', '/', BASE))
      .toBe(PLUGIN_URL)
  })

  test('encodes the plugin id', () => {
    expect(resolvePluginHttpUrl('a b', '/status?x=1', BASE))
      .toBe('https://ui.example.com/app/api/plugins/a%20b/http/status?x=1')
  })

  test('keeps legitimate escapes and query data encoded', () => {
    expect(resolvePluginHttpUrl('com.example.demo', '/files/report%20(final).pdf', BASE))
      .toBe(`${PLUGIN_URL}files/report%20(final).pdf`)
    expect(resolvePluginHttpUrl('com.example.demo', '/search?q=a%2Fb', BASE))
      .toBe(`${PLUGIN_URL}search?q=a%2Fb`)
    expect(resolvePluginHttpUrl('com.example.demo', '/unicode/%E4%B8%AD%E6%96%87', BASE))
      .toBe(`${PLUGIN_URL}unicode/%E4%B8%AD%E6%96%87`)
    expect(resolvePluginHttpUrl('com.example.demo', '/search?url=http://example.com', BASE))
      .toBe(`${PLUGIN_URL}search?url=http://example.com`)
  })

  test('keeps the result inside the plugin endpoints', () => {
    for (const path of ACCEPTED_PATHS) {
      const url = resolvePluginHttpUrl('com.example.demo', path, BASE)
      expect(url).toBeDefined()
      expect(url!.startsWith(PLUGIN_URL)).toBe(true)
    }
  })

  test('rejects the exact traversal and every variant before a URL exists', () => {
    for (const path of REJECTED_PATHS)
      expect(resolvePluginHttpUrl('com.example.demo', path, BASE)).toBeUndefined()
  })

  test('ignores the hash of the host URL', () => {
    expect(resolvePluginHttpUrl('com.example.demo', '/status', 'https://ui.example.com/app/#/plugins/com.example.demo/pages/status'))
      .toBe(`${PLUGIN_URL}status`)
  })
})
