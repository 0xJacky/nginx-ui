import type { InspectDimension, InspectFilter, Severity } from '@/api/inspect'
import { SEVERITY_BY_RANK } from '@/api/inspect'
import gettext from '@/gettext'

/** The fields a person can search, in the order the filter bar offers them. */
export type FilterField = Exclude<keyof InspectFilter, 'from' | 'to' | 'flagged' | 'min_severity' | 'min_duration_ms'>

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
