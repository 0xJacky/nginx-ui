import { describe, expect, test } from 'bun:test'

Object.assign(globalThis, {
  location: { protocol: 'http:' },
  window: {
    location: { href: 'http://ui.example.com/' },
  },
})
const { buildWebSocketUrl, buildWebSocketUrlWithQuery } = await import('../src/lib/websocket/url')

describe('buildWebSocketUrlWithQuery', () => {
  test('authenticates with the short token only', () => {
    const url = new URL(buildWebSocketUrlWithQuery('/api/certs/3/revoke?remove_remote=true', 'abcdefghijklmnop', { x_node_id: '2' }))
    expect(url.protocol).toBe('ws:')
    expect(url.pathname).toBe('/api/certs/3/revoke')
    expect(url.searchParams.getAll('token')).toEqual(['abcdefghijklmnop'])
    expect(url.searchParams.get('remove_remote')).toBe('true')
    expect(url.searchParams.get('x_node_id')).toBe('2')
  })

  test('leaves the credential out without a short token', () => {
    const url = new URL(buildWebSocketUrl('/api/events', '', 3))
    expect(url.searchParams.has('token')).toBe(false)
    expect(url.searchParams.get('x_node_id')).toBe('3')
  })
})
