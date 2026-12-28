import type { InspectFilter } from '@/api/inspect'

/** A condition tree of the filter, as the server reads it from `where`. */
export interface WhereCondition {
  field: WhereField
  operator: WhereOperator
  value: string
}

export interface WhereGroup {
  op: 'and' | 'or'
  conditions: WhereCondition[]
}

export interface Where {
  op: 'and' | 'or'
  groups: WhereGroup[]
}

export type WhereField
  = | 'host' | 'client' | 'country' | 'method' | 'path' | 'upstream' | 'sni' | 'tls_protocol'
    | 'user_agent' | 'kind' | 'rules' | 'status' | 'server_port' | 'duration_ms' | 'bytes_sent'
    | 'bytes_received' | 'score' | 'severity'

export type WhereOperator
  = | 'eq' | 'ne' | 'contains' | 'not_contains' | 'prefix' | 'suffix' | 'in' | 'not_in'
    | 'gt' | 'gte' | 'lt' | 'lte'

/** Fields that compare as numbers, as the server has them. */
export const NUMERIC_FIELDS: WhereField[] = [
  'status',
  'server_port',
  'duration_ms',
  'bytes_sent',
  'bytes_received',
  'score',
  'severity',
]

export const WHERE_FIELDS: WhereField[] = [
  'host',
  'path',
  'status',
  'client',
  'country',
  'method',
  'user_agent',
  'upstream',
  'rules',
  'duration_ms',
  'bytes_sent',
  'bytes_received',
  'score',
  'severity',
  'server_port',
  'sni',
  'tls_protocol',
  'kind',
]

const TEXT_OPERATORS: WhereOperator[] = [
  'eq',
  'ne',
  'contains',
  'not_contains',
  'prefix',
  'suffix',
  'in',
  'not_in',
]
const NUMERIC_OPERATORS: WhereOperator[] = [
  'eq',
  'ne',
  'gt',
  'gte',
  'lt',
  'lte',
  'in',
  'not_in',
]

export function operatorsOf(field: WhereField): WhereOperator[] {
  return NUMERIC_FIELDS.includes(field)
    ? NUMERIC_OPERATORS
    : TEXT_OPERATORS
}

export function whereFieldLabel(field: WhereField): string {
  const labels: Record<WhereField, string> = {
    host: $gettext('Host'),
    client: $gettext('Client'),
    country: $gettext('Country'),
    method: $gettext('Method'),
    path: $gettext('Path'),
    upstream: $gettext('Upstream'),
    sni: $gettext('SNI'),
    tls_protocol: $gettext('TLS Protocol'),
    user_agent: $gettext('User Agent'),
    kind: $gettext('Kind'),
    rules: $gettext('Rules'),
    status: $gettext('Status'),
    server_port: $gettext('Server Port'),
    duration_ms: $gettext('Duration (ms)'),
    bytes_sent: $gettext('Sent (bytes)'),
    bytes_received: $gettext('Received (bytes)'),
    score: $gettext('Risk Score'),
    severity: $gettext('Severity (1 info – 5 critical)'),
  }
  return labels[field] ?? field
}

export function operatorLabel(operator: WhereOperator): string {
  const labels: Record<WhereOperator, string> = {
    eq: $gettext('is'),
    ne: $gettext('is not'),
    contains: $gettext('contains'),
    not_contains: $gettext('does not contain'),
    prefix: $gettext('starts with'),
    suffix: $gettext('ends with'),
    in: $gettext('is one of'),
    not_in: $gettext('is none of'),
    gt: '>',
    gte: '≥',
    lt: '<',
    lte: '≤',
  }
  return labels[operator] ?? operator
}

export function emptyCondition(): WhereCondition {
  return { field: 'host', operator: 'eq', value: '' }
}

export function emptyGroup(): WhereGroup {
  return {
    op: 'and',
    conditions: [
      emptyCondition(),
    ],
  }
}

/** Reads the `where` of the filter; an unreadable one is no condition. */
export function parseWhere(raw: string | undefined): Where | null {
  if (!raw)
    return null
  try {
    const w = JSON.parse(raw) as Where
    if (!w || !Array.isArray(w.groups))
      return null
    return w
  }
  catch {
    return null
  }
}

/**
 * The fields, dimensions and conditions that tell what a request asked for,
 * which only administrators see: see ReadOnlyQuery in internal/inspect.
 */
const ADMIN_FIELDS: string[] = ['path', 'path_like', 'user_agent']

/** Drops the fields a read-only user can not query. */
export function offeredFields<T extends string>(fields: T[], isReadOnly: boolean): T[] {
  return isReadOnly
    ? fields.filter(field => !ADMIN_FIELDS.includes(field))
    : fields
}

/** Whether a filter names what a request asked for, which the server refuses read-only users. */
export function needsAdmin(filter: InspectFilter): boolean {
  const conditions = parseWhere(filter.where)?.groups.flatMap(g => g.conditions.map(c => c.field)) ?? []
  return !!filter.path || !!filter.path_like || !!filter.user_agent || conditions.some(field => ADMIN_FIELDS.includes(field))
}

/** Drops empty conditions and groups; null when nothing is left. */
export function compactWhere(w: Where): Where | null {
  const groups = w.groups
    .map(g => ({
      ...g,
      conditions: g.conditions.filter(c => c.value.trim() !== ''),
    }))
    .filter(g => g.conditions.length > 0)
  return groups.length
    ? { op: w.op, groups }
    : null
}

export function conditionCount(raw: string | undefined): number {
  return parseWhere(raw)?.groups.reduce((n, g) => n + g.conditions.length, 0) ?? 0
}

/** The tree in words, such as "(Status is 4xx or Path contains admin) and Host is a.example". */
export function whereSummary(raw: string | undefined): string {
  const w = parseWhere(raw)
  if (!w)
    return ''
  const join = (op: 'and' | 'or') => op === 'or'
    ? ` ${$gettext('or')} `
    : ` ${$gettext('and')} `
  const groups = w.groups.map(g => {
    const text = g.conditions
      .map(c => `${whereFieldLabel(c.field)} ${operatorLabel(c.operator)} ${c.value}`)
      .join(join(g.op))
    return w.groups.length > 1 && g.conditions.length > 1
      ? `(${text})`
      : text
  })
  return groups.join(join(w.op))
}
