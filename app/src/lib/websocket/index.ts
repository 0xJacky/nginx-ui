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
 * Adds to the options of a socket that authenticates with the short token of
 * the store: when a connection ends without having been open, the server may
 * have rejected that token, so another one is requested for the next attempt.
 */
function withTokenRenewal<T extends Omit<UseWebSocketOptions, 'autoReconnect' | 'autoConnect'>>(options?: T): T {
  let opened = false

  return {
    ...options,
    onConnected: ws => {
      opened = true
      options?.onConnected?.(ws)
    },
    onDisconnected: (ws, event) => {
      if (!opened)
        void useUserStore().renewShortToken(new URL(ws.url).searchParams.get('token') ?? '')
      opened = false
      options?.onDisconnected?.(ws, event)
    },
  } as T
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
  /** Authenticates with this short token instead of the one of the store. */
  credential?: string,
): UseWebSocketReturn<T> {
  const settings = useSettingsStore()

  // The selected node is fixed at call time. The credential is read on each
  // connection attempt, so a retry after a missing short token can succeed.
  // The URL is deliberately not watched (autoConnect is off): a short token
  // arriving later must not tear down an in-flight connection such as a
  // terminal or a log tail. /token/short is requested with skipAuthRedirect,
  // so a 403 from it (stale session-binding cookie) cannot log the user out.
  const nodeId = skipNodeProxy ? undefined : settings.node.id

  const resolveUrl = () => credential
    ? buildWebSocketUrlWithQuery(url, credential, extraQuery, nodeId)
    : resolveWebSocketUrl(url, extraQuery, nodeId)

  return vueUseWebSocket<T>(resolveUrl, {
    autoReconnect: resolveAutoReconnect(url, reconnect),
    immediate: true,
    autoClose: true,
    ...(credential
      ? options
      : withTokenRenewal(options)),
    autoConnect: false,
  })
}

/**
 * Opens a WebSocket for one action with a short token of its own, so it does
 * not depend on the age of the token in the store. The id of a verified
 * two-factor session is sent in a header to get a token that stands for it, so
 * it does not show in the URL; it is empty when two-factor authentication is
 * off. The connection does not reconnect: the token may expire after a minute.
 * Rejects when the server does not issue the token, which the user is told.
 */
// eslint-disable-next-line ts/no-explicit-any
export async function openSecureWebSocket<T = any>(
  url: string,
  secureSessionId: string,
  options?: Omit<UseWebSocketOptions, 'autoReconnect' | 'autoConnect'>,
  extraQuery?: Record<string, string | undefined>,
  skipNodeProxy = false,
): Promise<UseWebSocketReturn<T>> {
  // The selected node may change while the token is requested.
  const nodeId = skipNodeProxy
    ? undefined
    : useSettingsStore().node.id
  const credential = await useUserStore().fetchSecureShortToken(secureSessionId)

  return useWebSocket<T>(url, false, options, {
    ...extraQuery,
    x_node_id: extraQuery?.x_node_id ?? (nodeId
      ? String(nodeId)
      : undefined),
  }, true, credential)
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
      ...withTokenRenewal(options),
      autoReconnect: resolveAutoReconnect(url, reconnect),
      autoConnect: false,
      immediate: false,
      autoClose: false,
    },
  )
}
