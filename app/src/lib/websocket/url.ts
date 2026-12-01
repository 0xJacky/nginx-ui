/**
 * Pure URL builders for WebSocket endpoints. They read no store, so they can
 * be used and tested without the application state.
 */

function normalizeWebSocketEndpoint(url: string): string {
  if (/^[a-z][a-z\d+\-.]*:\/\//i.test(url) || url.startsWith('//')) {
    return url
  }

  return url.replace(/^\/+/, '')
}

function buildWebSocketBaseUrl(protocol: string): string {
  if (import.meta.env.DEV) {
    return `${protocol}//${window.location.host}/`
  }

  const baseUrl = new URL('./', window.location.href)
  baseUrl.protocol = protocol
  baseUrl.search = ''
  baseUrl.hash = ''

  return baseUrl.toString()
}

/**
 * Build WebSocket URL based on environment
 */
export function buildWebSocketUrl(url: string, shortToken: string, nodeId?: number): string {
  return buildWebSocketUrlWithQuery(url, shortToken, undefined, nodeId)
}

/**
 * A browser WebSocket cannot send an Authorization header, so the credential
 * travels in the query string, where proxies and access logs record it. Only
 * the short token, a separate credential issued for this purpose, is ever put
 * there; the session JWT never is. Without a short token the URL carries no
 * credential and the server rejects the handshake.
 */
export function buildWebSocketUrlWithQuery(
  url: string,
  shortToken: string,
  extraQuery?: Record<string, string | undefined>,
  nodeId?: number,
): string {
  const protocol = location.protocol === 'https:'
    ? 'wss:'
    : 'ws:'
  const basePath = buildWebSocketBaseUrl(protocol)

  const wsUrl = new URL(normalizeWebSocketEndpoint(url), basePath)

  if (shortToken) {
    wsUrl.searchParams.set('token', shortToken)
  }

  if (nodeId && nodeId > 0) {
    wsUrl.searchParams.set('x_node_id', String(nodeId))
  }

  if (extraQuery) {
    Object.entries(extraQuery).forEach(([key, value]) => {
      if (value) {
        wsUrl.searchParams.set(key, value)
      }
    })
  }

  return wsUrl.toString()
}
