import type { UseWebSocketOptions, UseWebSocketReturn } from '@vueuse/core'
import { useWebSocket as vueUseWebSocket } from '@vueuse/core'
import { useSettingsStore, useUserStore } from '@/pinia'
import { buildWebSocketUrlWithQuery } from './url'

export { buildWebSocketUrl, buildWebSocketUrlWithQuery } from './url'

/** Drop the query and fragment from a socket URL before logging it: they carry the short token. */
function loggableWebSocketUrl(url: string): string {
  const query = url.search(/[?#]/)
  return query === -1
    ? url
    : url.slice(0, query)
}

function resolveAutoReconnect(url: string, reconnect: boolean): UseWebSocketOptions['autoReconnect'] {
  return reconnect
    ? {
        retries: 10,
        delay: 1000,
        onFailed: () => {
          console.warn(`Failed to reconnect to WebSocket after 10 retries: ${loggableWebSocketUrl(url)}`)
        },
      }
    : false
}

/**
 * Returns the URL for the next connection attempt with the current short
 * token. The session JWT is never put in a WebSocket URL. When there is no
 * short token yet, a request for one starts (it reports a failure to the user)
 * and this attempt goes out without a credential, which the server rejects;
 * the next attempt, an autoReconnect retry included, picks the token up.
 */
function resolveWebSocketUrl(
  url: string,
  extraQuery: Record<string, string | undefined> | undefined,
  nodeId: number | undefined,
): string {
  const userStore = useUserStore()
  if (userStore.isLogin && !userStore.shortToken)
    void userStore.ensureShortToken()

  return buildWebSocketUrlWithQuery(url, userStore.shortToken, extraQuery, nodeId)
}

/**
 * Create a WebSocket connection using VueUse
 * @param url - The WebSocket endpoint URL
 * @param reconnect - Whether to enable auto-reconnect (default: true)
 * @param options - Additional VueUse WebSocket options
 */
// eslint-disable-next-line ts/no-explicit-any
export function useWebSocket<T = any>(
  url: string,
  reconnect: boolean = true,
  options?: Omit<UseWebSocketOptions, 'autoReconnect' | 'autoConnect'>,
  extraQuery?: Record<string, string | undefined>,
  /** Connects to this server even while a remote node is selected. */
  skipNodeProxy = false,
): UseWebSocketReturn<T> {
  const settings = useSettingsStore()

  // The selected node is fixed at call time. The credential is read on each
  // connection attempt, so a retry after a missing short token can succeed.
  // The URL is deliberately not watched (autoConnect is off): a short token
  // arriving later must not tear down an in-flight connection such as a
  // terminal or a log tail. /token/short is requested with skipAuthRedirect,
  // so a 403 from it (stale session-binding cookie) cannot log the user out.
  const nodeId = skipNodeProxy ? undefined : settings.node.id

  return vueUseWebSocket<T>(() => resolveWebSocketUrl(url, extraQuery, nodeId), {
    autoReconnect: resolveAutoReconnect(url, reconnect),
    immediate: true,
    autoClose: true,
    ...options,
    autoConnect: false,
  })
}

/**
 * Create a WebSocket owned by a Pinia store (or anything else that outlives a
 * login session).
 *
 * useWebSocket() fixes the selected node when it is called, which is right for
 * a page-scoped socket that is recreated on every mount. A store is set up
 * once per tab, though, and logging out and back in or switching nodes happens
 * without a reload. Here the whole URL, node and credential alike, is resolved
 * on each connection attempt — the first open and every autoReconnect retry —
 * so reconnects always carry the current session and node.
 *
 * The URL is deliberately not watched (autoConnect is off): a changing token
 * must not tear down a healthy connection, only the next dial picks it up.
 * The socket starts closed and stays open until close() is called; lifecycle
 * belongs to the owner.
 */
// eslint-disable-next-line ts/no-explicit-any
export function useStoreWebSocket<T = any>(
  url: string,
  reconnect: boolean = true,
  options?: Omit<UseWebSocketOptions, 'autoReconnect' | 'autoConnect' | 'immediate' | 'autoClose'>,
  extraQuery?: Record<string, string | undefined>,
): UseWebSocketReturn<T> {
  const settings = useSettingsStore()

  return vueUseWebSocket<T>(
    () => resolveWebSocketUrl(url, extraQuery, settings.node.id),
    {
      ...options,
      autoReconnect: resolveAutoReconnect(url, reconnect),
      autoConnect: false,
      immediate: false,
      autoClose: false,
    },
  )
}
