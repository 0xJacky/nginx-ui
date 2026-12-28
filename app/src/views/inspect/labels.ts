import type { InspectDimension, InspectFilter, Severity } from '@/api/inspect'
import { SEVERITY_BY_RANK } from '@/api/inspect'
import gettext from '@/gettext'

/** The fields a person can search, in the order the filter bar offers them. */
export type FilterField = Exclude<keyof InspectFilter, 'from' | 'to' | 'flagged' | 'min_severity' | 'min_duration_ms' | 'min_bytes_received' | 'where'>

// Labels are resolved on every call so a language switch is reflected.
export function fieldLabel(field: keyof InspectFilter | InspectDimension): string {
  const labels: Record<string, string> = {
    kind: $gettext('Kind'),
    host: $gettext('Host'),
    client: $gettext('Client'),
    country: $gettext('Country'),
    method: $gettext('Method'),
    path: $gettext('Path'),
    path_like: $gettext('Path contains'),
    status: $gettext('Status'),
    upstream: $gettext('Upstream'),
    sni: $gettext('SNI'),
    tls_protocol: $gettext('TLS Protocol'),
    user_agent: $gettext('User Agent'),
    server_port: $gettext('Server Port'),
    rule: $gettext('Rule'),
    category: $gettext('Category'),
    min_severity: $gettext('Minimum Severity'),
    flagged: $gettext('With Findings'),
    min_duration_ms: $gettext('Slower Than (ms)'),
    min_bytes_received: $gettext('Larger Than'),
    where: $gettext('Filter conditions'),
  }
  return labels[field] ?? field
}

export const SEARCH_FIELDS: FilterField[] = [
  'host',
  'client',
  'path_like',
  'path',
  'status',
  'method',
  'country',
  'rule',
  'category',
  'upstream',
  'user_agent',
  'sni',
  'tls_protocol',
  'server_port',
  'kind',
]

export const SEVERITIES: Severity[] = [
  'info',
  'low',
  'medium',
  'high',
  'critical',
]

export function severityLabel(severity: Severity | ''): string {
  const labels: Record<Severity, string> = {
    info: $gettext('Info'),
    low: $gettext('Low'),
    medium: $gettext('Medium'),
    high: $gettext('High'),
    critical: $gettext('Critical'),
  }
  return severity
    ? labels[severity]
    : $gettext('None')
}

/** Tag color of a severity. The tag always carries the label as well. */
export function severityColor(severity: Severity | ''): string {
  switch (severity) {
    case 'critical':
      return 'error'
    case 'high':
      return 'volcano'
    case 'medium':
      return 'warning'
    case 'low':
      return 'processing'
    default:
      return 'default'
  }
}

export function severityOfRank(rank: number): Severity | '' {
  return SEVERITY_BY_RANK[rank] ?? ''
}

export function categoryLabel(category: string): string {
  const labels: Record<string, string> = {
    injection: $gettext('Injection'),
    traversal: $gettext('Path Traversal'),
    xss: $gettext('Cross-Site Scripting'),
    probe: $gettext('Probing'),
    scanner: $gettext('Scanner'),
    abuse: $gettext('Abuse'),
    protocol: $gettext('Protocol'),
    availability: $gettext('Availability'),
    performance: $gettext('Performance'),
  }
  return labels[category] ?? category
}

/** Tag color of an HTTP status, by class. */
export function statusColor(status: number): string {
  if (status >= 500)
    return 'magenta'
  if (status >= 400)
    return 'gold'
  if (status >= 300)
    return 'cyan'
  if (status >= 200)
    return 'blue'
  return 'default'
}

export function formatCount(value: number | undefined): string {
  return (value ?? 0).toLocaleString()
}

export function formatMs(value: number | undefined): string {
  const ms = value ?? 0
  if (ms >= 1000) {
    return `${(ms / 1000).toFixed(ms >= 10000
      ? 0
      : 2)} s`
  }
  return `${Math.round(ms)} ms`
}

export function formatPercent(ratio: number | undefined): string {
  const value = (ratio ?? 0) * 100
  if (value === 0)
    return '0%'
  if (value < 0.1)
    return '<0.1%'
  return `${value.toFixed(value < 10
    ? 1
    : 0)}%`
}

/** A flag emoji for a two-letter country code. Windows shows it as two letters. */
export function countryFlag(code: string | undefined): string {
  if (!code || code.length !== 2)
    return ''
  const base = 0x1F1E6 - 'A'.charCodeAt(0)
  return String.fromCodePoint(...code.toUpperCase().split('').map(c => base + c.charCodeAt(0)))
}

/**
 * The name of a two-letter country code in the given language, such as
 * "Germany" for "DE", or the code itself when the browser has no name for it.
 */
export function countryName(code: string | undefined, locale: string = gettext.current): string {
  if (!code)
    return ''
  const upper = code.toUpperCase()
  try {
    return new Intl.DisplayNames([
      locale.replace('_', '-'),
      'en',
    ], { type: 'region' }).of(upper) ?? upper
  }
  catch {
    return upper
  }
}

/** A country as "🇩🇪 Germany (DE)", or "" when there is none. */
export function countryLabel(code: string | undefined, locale?: string): string {
  if (!code)
    return ''
  const name = countryName(code, locale)
  const upper = code.toUpperCase()
  const flag = countryFlag(upper)
  const text = name === upper
    ? upper
    : `${name} (${upper})`
  return flag
    ? `${flag} ${text}`
    : text
}

/**
 * Reason phrases of the well-known HTTP status codes, and of the codes nginx
 * uses for itself. They are protocol names and stay in English.
 */
const STATUS_TEXT: Record<number, string> = {
  100: 'Continue',
  101: 'Switching Protocols',
  103: 'Early Hints',
  200: 'OK',
  201: 'Created',
  202: 'Accepted',
  204: 'No Content',
  206: 'Partial Content',
  301: 'Moved Permanently',
  302: 'Found',
  303: 'See Other',
  304: 'Not Modified',
  307: 'Temporary Redirect',
  308: 'Permanent Redirect',
  400: 'Bad Request',
  401: 'Unauthorized',
  403: 'Forbidden',
  404: 'Not Found',
  405: 'Method Not Allowed',
  406: 'Not Acceptable',
  408: 'Request Timeout',
  409: 'Conflict',
  410: 'Gone',
  411: 'Length Required',
  412: 'Precondition Failed',
  413: 'Content Too Large',
  414: 'URI Too Long',
  415: 'Unsupported Media Type',
  416: 'Range Not Satisfiable',
  421: 'Misdirected Request',
  422: 'Unprocessable Content',
  425: 'Too Early',
  426: 'Upgrade Required',
  428: 'Precondition Required',
  429: 'Too Many Requests',
  431: 'Request Header Fields Too Large',
  444: 'No Response (nginx)',
  451: 'Unavailable For Legal Reasons',
  494: 'Request Header Too Large (nginx)',
  495: 'SSL Certificate Error (nginx)',
  496: 'SSL Certificate Required (nginx)',
  497: 'HTTP Request Sent to HTTPS Port (nginx)',
  499: 'Client Closed Request (nginx)',
  500: 'Internal Server Error',
  501: 'Not Implemented',
  502: 'Bad Gateway',
  503: 'Service Unavailable',
  504: 'Gateway Timeout',
  505: 'HTTP Version Not Supported',
}

/** The reason phrase of a status, such as "Not Found" for 404, or "". */
export function statusText(status: number | string | undefined): string {
  return STATUS_TEXT[Number(status)] ?? ''
}

/**
 * The reason phrase of a status, such as "Not Found", or "Unknown" for a code
 * that has none; empty when there is no status, as for a stream.
 */
export function statusDescription(status: number | string | undefined): string {
  if (status === undefined || status === '' || Number(status) === 0)
    return ''
  return statusText(status) || $gettext('Unknown')
}

/** A status as "404 Not Found", or the bare code when it is not well known. */
export function statusLabel(status: number | string | undefined): string {
  if (status === undefined || status === '' || Number(status) === 0)
    return ''
  const text = statusText(status)
  return text
    ? `${status} ${text}`
    : String(status)
}

/** Where an address that has no country belongs. */
export type AddressScope = 'loopback' | 'internal' | 'vpn' | 'link-local' | ''

function ipv4Octets(ip: string): number[] | null {
  const parts = ip.split('.')
  if (parts.length !== 4)
    return null
  const octets = parts.map(p => (/^\d{1,3}$/.test(p)
    ? Number(p)
    : Number.NaN))
  return octets.every(o => o >= 0 && o <= 255)
    ? octets
    : null
}

/**
 * The scope of a client address: loopback (127.0.0.0/8, ::1), internal
 * (RFC 1918 private ranges and IPv6 unique local fc00::/7), VPN (the RFC 6598
 * shared range 100.64.0.0/10, used by carrier NAT and by VPNs such as
 * Tailscale, and Tailscale's fd7a:115c:a1e0::/48) or link-local
 * (169.254.0.0/16, fe80::/10). "" for a public or unreadable address.
 */
export function addressScope(address: string | undefined): AddressScope {
  if (!address)
    return ''
  let ip = address.trim().toLowerCase()
  if (ip.startsWith('[')) {
    const end = ip.indexOf(']')
    ip = ip.slice(1, end > 0
      ? end
      : undefined)
  }
  ip = ip.split('%')[0]
  const mapped = ip.match(/^::ffff:(\d+\.\d+\.\d+\.\d+)$/)
  if (mapped)
    ip = mapped[1]

  const v4 = ipv4Octets(ip)
  if (v4) {
    const [a, b] = v4
    if (a === 127)
      return 'loopback'
    if (a === 10 || (a === 172 && b >= 16 && b <= 31) || (a === 192 && b === 168))
      return 'internal'
    if (a === 100 && b >= 64 && b <= 127)
      return 'vpn'
    if (a === 169 && b === 254)
      return 'link-local'
    return ''
  }
  if (!ip.includes(':'))
    return ''
  if (ip === '::1')
    return 'loopback'
  if (ip.startsWith('fd7a:115c:a1e0:'))
    return 'vpn'
  if (/^f[cd][0-9a-f]{2}:/.test(ip))
    return 'internal'
  if (/^fe[89ab][0-9a-f]:/.test(ip))
    return 'link-local'
  return ''
}

export function addressScopeLabel(scope: AddressScope): string {
  switch (scope) {
    case 'loopback':
      return $gettext('Loopback')
    case 'internal':
      return $gettext('Internal')
    case 'vpn':
      return $gettext('VPN / CGNAT')
    case 'link-local':
      return $gettext('Link-local')
    default:
      return ''
  }
}

/**
 * Where a client is: its country, or for an address no country covers, its
 * scope such as "Internal". "" when neither is known.
 */
export function originLabel(country: string | undefined, address: string | undefined): string {
  return countryLabel(country) || addressScopeLabel(addressScope(address))
}
