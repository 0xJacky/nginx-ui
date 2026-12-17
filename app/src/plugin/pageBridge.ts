/** Message a sandboxed static page sends to call its plugin's HTTP endpoints. */
export const PAGE_HTTP_MESSAGE = 'nginx-ui:http'

/** Message that carries the host theme, in both directions. */
export const PAGE_THEME_MESSAGE = 'nginx-ui:theme'

export type PageHttpMethod = 'GET' | 'HEAD' | 'POST' | 'PUT' | 'PATCH' | 'DELETE'

/** Request a sandboxed static page sends over `PAGE_HTTP_MESSAGE`. */
export interface PageHttpRequest {
  id: string | number
  method: PageHttpMethod
  path: string
  body?: unknown
}

/** Reply the host posts when it refuses an `nginx-ui:http` request. */
export interface PageHttpFailureReply {
  type: typeof PAGE_HTTP_MESSAGE
  id: string | number
  ok: false
  error: string
}

const PAGE_HTTP_METHODS: readonly PageHttpMethod[] = [
  'GET',
  'HEAD',
  'POST',
  'PUT',
  'PATCH',
  'DELETE',
]

const MAX_PAGE_PATH = 2048
const MAX_PAGE_ID = 64
const MAX_DECODE_LAYERS = 8

/** Bytes a percent escape must never carry: they separate path segments. */
const ENCODED_SEPARATOR_BYTES = new Set([0x2F, 0x5C])

/** Reads the two hex digits of an escape starting at `index`, if they are valid. */
function hexByte(value: string, index: number): number | undefined {
  const hex = value.slice(index + 1, index + 3)
  if (!/^[0-9a-f]{2}$/i.test(hex))
    return undefined
  return Number.parseInt(hex, 16)
}

/** True when every `%` of the string starts a well-formed `%HH` escape. */
function hasWellFormedEscapes(value: string): boolean {
  for (let index = 0; index < value.length; index++) {
    if (value[index] !== '%')
      continue
    if (hexByte(value, index) === undefined)
      return false
    index += 2
  }
  return true
}

/** True for a C0, DEL or C1 control code point. */
function hasControlCharacter(value: string): boolean {
  for (const character of value) {
    const codePoint = character.codePointAt(0) ?? 0
    if (codePoint <= 0x1F || (codePoint >= 0x7F && codePoint <= 0x9F))
      return true
  }
  return false
}

/**
 * True when an escape encodes a path separator, directly or as escaped hex
 * digits: `%35%63` decodes to `5c` and `%32%66` to `2f`, which a later decoder
 * turns into a separator.
 */
function hasEncodedSeparator(value: string): boolean {
  for (let index = 0; index < value.length; index++) {
    if (value[index] !== '%')
      continue

    const byte = hexByte(value, index)
    if (byte === undefined)
      continue
    if (ENCODED_SEPARATOR_BYTES.has(byte))
      return true

    const nextIndex = index + 3
    if (value[nextIndex] === '%') {
      const nextByte = hexByte(value, nextIndex)
      if (nextByte !== undefined) {
        const pair = `${String.fromCharCode(byte)}${String.fromCharCode(nextByte)}`.toLowerCase()
        if (pair === '2f' || pair === '5c')
          return true
      }
    }

    index += 2
  }
  return false
}

/**
 * Decodes one layer of percent escapes. A literal `%` left by an earlier layer
 * is data, so it is protected from `decodeURIComponent`. Invalid UTF-8, such
 * as an overlong encoding, throws and rejects the path.
 */
function decodeEscapes(value: string): string | undefined {
  let escaped = ''
  for (let index = 0; index < value.length; index++) {
    if (value[index] !== '%') {
      escaped += value[index]
      continue
    }
    if (hexByte(value, index) === undefined) {
      escaped += '%25'
      continue
    }
    escaped += value.slice(index, index + 3)
    index += 2
  }

  try {
    return decodeURIComponent(escaped)
  }
  catch {
    return undefined
  }
}

/** True when a decoded path contains a `.` or `..` segment. */
function hasDotSegment(value: string): boolean {
  return value.split('/').some(segment => segment === '.' || segment === '..')
}

/**
 * Validates the path part in both forms: the raw form for structure and the
 * iteratively decoded form for semantics. The browser resolves the raw form,
 * but nginx and Go consume the decoded one, so checking only the raw text
 * would let an encoded separator or dot segment through.
 */
function isSafePathPart(raw: string): boolean {
  // The URL parser strips leading and trailing spaces before it resolves the
  // path, so `/a/.. ` would pass the dot segment check below and still resolve
  // `..`.
  if (raw !== raw.trim())
    return false
  if (!raw.startsWith('/') || raw.startsWith('//') || raw.includes('//'))
    return false
  if (raw.includes('\\') || raw.includes('#'))
    return false
  if (hasControlCharacter(raw) || !hasWellFormedEscapes(raw))
    return false

  let current = raw
  for (let layer = 0; layer < MAX_DECODE_LAYERS; layer++) {
    if (hasEncodedSeparator(current))
      return false

    const decoded = decodeEscapes(current)
    if (decoded === undefined)
      return false
    if (hasControlCharacter(decoded) || decoded.includes('\\') || decoded.includes('//'))
      return false

    if (decoded === current)
      return !hasDotSegment(decoded)
    current = decoded
  }

  // The path is still changing after the layer cap, so arbitrary nesting could
  // hide a separator: refuse it instead of decoding without a bound.
  return false
}

/**
 * Validates the query as data. Escaped separators and dots are legitimate
 * there, so only malformed escapes, fragments and controls are refused; the
 * path rules above never apply to it.
 */
function isSafeQueryPart(raw: string): boolean {
  if (raw.includes('#') || hasControlCharacter(raw) || !hasWellFormedEscapes(raw))
    return false

  let current = raw
  for (let layer = 0; layer < MAX_DECODE_LAYERS; layer++) {
    const decoded = decodeEscapes(current)
    if (decoded === undefined)
      return false
    if (hasControlCharacter(decoded))
      return false
    if (decoded === current)
      return true
    current = decoded
  }

  return false
}

/** True for a path the bridge may hand to a plugin endpoint. */
function isPageHttpPath(path: unknown): path is string {
  if (typeof path !== 'string' || path.length === 0 || path.length > MAX_PAGE_PATH)
    return false

  const queryIndex = path.indexOf('?')
  const rawPath = queryIndex === -1
    ? path
    : path.slice(0, queryIndex)
  const rawQuery = queryIndex === -1
    ? ''
    : path.slice(queryIndex + 1)

  return isSafePathPart(rawPath) && isSafeQueryPart(rawQuery)
}

/** True for the correlation id of a page request. */
function isValidPageHttpID(id: unknown): id is string | number {
  return (typeof id === 'string' && id.length >= 1 && id.length <= MAX_PAGE_ID)
    || (typeof id === 'number' && Number.isFinite(id))
}

/**
 * Reads a message from a static page. Anything but the exact shape the bridge
 * accepts is ignored, so a malformed message can neither reach a plugin nor
 * make the host throw.
 */
export function parsePageHttpRequest(data: unknown): PageHttpRequest | undefined {
  if (!data || typeof data !== 'object')
    return undefined

  const message = data as Record<string, unknown>
  if (message.type !== PAGE_HTTP_MESSAGE)
    return undefined

  const { id, method, path, body } = message

  if (!isValidPageHttpID(id))
    return undefined

  if (typeof method !== 'string' || !PAGE_HTTP_METHODS.includes(method as PageHttpMethod))
    return undefined

  if (!isPageHttpPath(path))
    return undefined

  return {
    id,
    method: method as PageHttpMethod,
    path,
    body,
  }
}

/**
 * Builds the `ok: false` reply for a shape-valid `nginx-ui:http` message the
 * host refuses before a request exists, such as a refused path or method. A
 * page waiting on a reply for its `id` would otherwise never settle.
 *
 * Returns undefined when the message is not an `nginx-ui:http` message or
 * carries no valid id: there is then no request to correlate and no address
 * for a reply.
 */
export function buildPageHttpRejection(data: unknown): PageHttpFailureReply | undefined {
  if (!data || typeof data !== 'object')
    return undefined

  const message = data as Record<string, unknown>
  if (message.type !== PAGE_HTTP_MESSAGE || !isValidPageHttpID(message.id))
    return undefined

  const methodAllowed = typeof message.method === 'string'
    && PAGE_HTTP_METHODS.includes(message.method as PageHttpMethod)
  return {
    type: PAGE_HTTP_MESSAGE,
    id: message.id,
    ok: false,
    error: methodAllowed
      ? 'The path is outside the plugin HTTP endpoints.'
      : 'The method is not allowed.',
  }
}

/**
 * Resolves `path` under the HTTP endpoints of the plugin with `pluginId`.
 *
 * The page has an opaque origin and cannot build an absolute host URL, so the
 * host resolves it from its own location. The origin and the pathname prefix
 * check below are defense in depth: URL resolution leaves percent escapes
 * encoded, so it cannot see an encoded separator. The decoded validation in
 * `isPageHttpPath` is what refuses that path before a URL is built.
 */
export function resolvePluginHttpUrl(pluginId: string, path: string, baseHref: string): string | undefined {
  if (!isPageHttpPath(path))
    return undefined

  let base: URL
  try {
    base = new URL(`./api/plugins/${encodeURIComponent(pluginId)}/http/`, baseHref)
  }
  catch {
    return undefined
  }

  let resolved: URL
  try {
    resolved = new URL(path.slice(1), base)
  }
  catch {
    return undefined
  }

  if (resolved.origin !== base.origin || !resolved.pathname.startsWith(base.pathname))
    return undefined

  return resolved.href
}

/**
 * True when the browser did not report a final response URL, or when that URL
 * stayed under the origin and HTTP prefix of the plugin with `pluginBaseUrl`.
 *
 * The browser follows a redirect with the headers the host attached, so a
 * same-origin redirect to the REST API or another plugin would hand those
 * credentials away. The backend refuses such redirects; this check is defense
 * in depth for a host or proxy that still follows them.
 */
export function isPluginResponseUrl(responseUrl: string | undefined, pluginBaseUrl: string): boolean {
  if (!responseUrl)
    return true

  let actual: URL
  let base: URL
  try {
    actual = new URL(responseUrl)
    base = new URL(pluginBaseUrl)
  }
  catch {
    return false
  }

  return actual.origin === base.origin && actual.pathname.startsWith(base.pathname)
}

/**
 * True when an axios response, successful or failed, carries no final URL or
 * one that stayed under the plugin HTTP prefix. Both branches of the bridge
 * forward data only after this check, so a followed redirect can never hand
 * the page the body of the REST API or another plugin.
 */
export function isResponseFromPlugin(
  response: { request?: unknown } | undefined,
  pluginBaseUrl: string,
): boolean {
  const responseUrl = (response?.request as { responseURL?: string } | undefined)?.responseURL
  return isPluginResponseUrl(responseUrl, pluginBaseUrl)
}
