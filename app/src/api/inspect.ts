import type { ModelBase } from '@/api/curd'
import { http } from '@uozi-admin/request'

export type InspectKind = 'http' | 'stream'
export type Severity = 'info' | 'low' | 'medium' | 'high' | 'critical'

/** Severity of a stored row is a rank: 0 none, 1 info ... 5 critical. */
export const SEVERITY_BY_RANK: (Severity | '')[] = [
  '',
  'info',
  'low',
  'medium',
  'high',
  'critical',
]

/**
 * The filter every query takes. Each field narrows the selection; every
 * dimension of /inspect/top can be drilled into by setting the field of the
 * same name.
 */
export interface InspectFilter {
  /** Unix seconds. */
  from?: number
  /** Unix seconds. */
  to?: number
  kind?: InspectKind
  host?: string
  client?: string
  country?: string
  method?: string
  path?: string
  path_like?: string
  /** A status code or a class such as 5xx. */
  status?: string
  upstream?: string
  sni?: string
  tls_protocol?: string
  user_agent?: string
  server_port?: number
  rule?: string
  category?: string
  min_severity?: Severity
  flagged?: boolean
  min_duration_ms?: number
  /** Keeps larger requests, such as uploads. */
  min_bytes_received?: number
  /** A condition tree as JSON, see views/inspect/where.ts. */
  where?: string
}

/** The columns events can be sorted by. */
export type InspectEventSortColumn = 'ts' | 'client' | 'country' | 'host' | 'method' | 'path' | 'status' | 'duration_ms' | 'bytes_sent' | 'bytes_received' | 'score' | 'severity'

export interface InspectEventSort {
  column: InspectEventSortColumn
  desc: boolean
}

export interface InspectEventPage {
  events: InspectEventRow[]
  /** Cursor of the next page of the newest-first list, 0 at the end. */
  next: number
  /** Offset of the next page of a sorted list, absent at the end. */
  next_offset?: number
}

export type InspectDimension
  = | 'host' | 'client' | 'country' | 'path' | 'method' | 'status' | 'upstream'
    | 'sni' | 'tls_protocol' | 'user_agent' | 'server_port' | 'rule' | 'category'

export interface ReceiverStats {
  received: number
  malformed: number
  dropped: number
}

export interface MaintenanceReport {
  at: string
  took_seconds: number
  expired_events: number
  expired_findings: number
  expired_rollups: number
  evicted_events: number
  evicted_findings: number
  evicted_rollups: number
  freed_pages: number
  error?: string
}

export interface InspectUsage {
  file_bytes: number
  used_bytes: number
  events: number
  findings: number
  rollups: number
  /** Unix milliseconds. */
  oldest_event: number
}

export interface InspectStatus {
  enabled: boolean
  running: boolean
  listen_address: string
  error?: string
  receiver: ReceiverStats
  stored: number
  write_errors: number
  last_write: string
  database: string
  maintenance: MaintenanceReport
  mode: 'observe' | 'enforce'
  auto_blocked: number
  usage?: InspectUsage
}

export interface InspectCapabilities {
  http_ssl: boolean
  alpn: boolean
  stream: boolean
  stream_ssl: boolean
  stream_ssl_preread: boolean
}

export interface InspectSnippets {
  capabilities: InspectCapabilities
  http_format: string
  http_access_log: string
  stream_format: string
  stream_access_log: string
}

export interface InspectOverview {
  from: string
  to: string
  /** "rollups" or "events": filters on fields the summaries lack read events. */
  source: string
  /** True when counted from stored events, which are sampled. */
  sampled: boolean
  requests: number
  stored: number
  status_2xx: number
  status_3xx: number
  status_4xx: number
  status_5xx: number
  error_rate: number
  bytes_sent: number
  bytes_received: number
  /** The whole size of the requests that ended in the range; bytes_sent and bytes_received count what was transferring in it. */
  completed_sent: number
  completed_received: number
  avg_ms: number
  p50_ms: number
  p95_ms: number
  p99_ms: number
  max_ms: number
  clients: number
  findings: number
  findings_by_severity: Partial<Record<Severity, number>>
}

export interface InspectPoint {
  /** Unix seconds, start of the bucket. */
  time: number
  requests: number
  status_2xx: number
  status_3xx: number
  status_4xx: number
  status_5xx: number
  bytes_sent: number
  bytes_received?: number
  /** The whole size of the requests that ended in the bucket. */
  completed_sent?: number
  completed_received?: number
  avg_ms: number
  p95_ms: number
  findings: number
}

/** What /inspect/top ranks by. */
export type InspectTopBy = 'requests' | 'bytes' | 'bytes_sent' | 'bytes_received'

export interface InspectSeries {
  /** Seconds per point. */
  bucket: number
  /** The values, busiest first. */
  keys: string[]
  /** Every point has one more value, the rest summed. */
  other: boolean
  points: { time: number, values: number[] }[]
}

/** The formats the server writes an export in. */
export type InspectExportFormat = 'csv' | 'tsv' | 'json' | 'ndjson'

/** The most rows one export holds, as the server caps it. */
export const INSPECT_EXPORT_MAX_ROWS = 100000

export interface InspectExportOptions {
  kind: 'events' | 'findings'
  format: InspectExportFormat
  limit: number
  /** Requests only: the order of the table. */
  sort?: InspectEventSort | null
}

/**
 * The head of a JSON export, before its records: the first line of an NDJSON
 * export holds it under "export".
 */
export interface InspectExportHead {
  exported_at: string
  table: 'requests' | 'findings'
  /** The filters that were set, with the time window as it was applied. */
  filters: Record<string, unknown>
  sort?: {
    column: string
    order: 'asc' | 'desc'
  }
  limit: number
}

/** A JSON export. */
export interface InspectExportDocument extends InspectExportHead {
  records: Record<string, unknown>[]
  count: number
}

/** What the rows of a ranking add up to: every matching stored request. */
export interface InspectTopTotal {
  requests: number
  bytes: number
  bytes_received: number
}

export interface InspectTopResult {
  dimension: InspectDimension
  rows: InspectTopRow[]
  total?: InspectTopTotal
}

export interface InspectTopRow {
  value: string
  requests: number
  /** 5xx. */
  errors: number
  /** 4xx. */
  denied: number
  /** Events with a finding. */
  flagged: number
  /** Sent. */
  bytes: number
  bytes_received?: number
  avg_ms: number
  clients: number
  max_score: number
  /** Unix milliseconds. */
  last_seen: number
}

export interface InspectEventRow {
  id: number
  /** Unix milliseconds. */
  ts: number
  kind: InspectKind
  client: string
  country: string
  host: string
  server_port: number
  method: string
  path: string
  has_query: boolean
  status: number
  duration_ms: number
  bytes_sent: number
  bytes_received: number
  upstream: string
  upstream_status: string
  tls_protocol: string
  sni: string
  user_agent: string
  score: number
  severity: number
  /** Comma-separated rules that fired. */
  rules: string
  stored_by: string
}

export interface InspectFindingRow {
  id: number
  ts: number
  event_id: number
  kind: InspectKind
  client: string
  country: string
  host: string
  path: string
  rule: string
  category: string
  severity: number
  title: string
  field: string
  evidence: string
}

export interface InspectFinding {
  rule: string
  category: string
  severity: Severity
  title: string
  field?: string
  evidence?: string
}

/** An inspected request or stream session as nginx reported it. */
export interface InspectEvent {
  kind: InspectKind
  time: string
  request_id?: string
  connection: number
  connection_requests?: number
  remote_addr: string
  country?: string
  remote_port: number
  /** The address that connected to nginx, when the PROXY protocol named another client. */
  peer_addr?: string
  peer_port?: number
  /** The request came over a listener with the PROXY protocol on. */
  proxy_protocol?: boolean
  remote_user?: string
  server_addr: string
  server_port: number
  server_name?: string
  host?: string
  scheme?: string
  method?: string
  uri?: string
  query?: string
  protocol?: string
  user_agent?: string
  referer?: string
  content_length?: number
  auth_scheme?: string
  request_headers?: Record<string, string>
  response_headers?: Record<string, string>
  body?: string
  body_truncated?: boolean
  status: number
  request_length?: number
  bytes_sent: number
  body_bytes_sent?: number
  bytes_received?: number
  /** Seconds. */
  duration: number
  upstream_addr?: string
  upstream_status?: string
  upstream_response_time?: number
  upstream_connect_time?: number
  upstream_header_time?: number
  upstream_first_byte_time?: number
  upstream_cache_status?: string
  upstream_bytes_sent?: number
  upstream_bytes_received?: number
  tls_protocol?: string
  tls_cipher?: string
  tls_server_name?: string
  tls_session_reused?: boolean
  tls_client_verify?: string
  tls_alpn?: string
  transport?: string
  preread_sni?: string
  preread_alpn?: string
  preread_protocol?: string
}

export interface InspectEventDetail {
  row: InspectEventRow
  event: InspectEvent | null
  findings: InspectFindingRow[]
}

export interface InspectClient {
  addr: string
  first_seen: string
  last_seen: string
  requests: number
  sessions: number
  errors: number
  /** What nginx sent the client and received from it, in bytes. */
  bytes_sent: number
  bytes_received: number
  findings: number
  score: number
  last_rules?: string[]
}

export interface InspectLive {
  event: InspectEvent
  findings?: InspectFinding[]
  score: number
  stored: boolean
}

export interface InspectLiveMessage {
  events: InspectLive[]
  skipped: number
}

export interface InspectFileState {
  name: string
  /** Whether all, some or none of its server blocks are inspected. */
  inspected: 'all' | 'some' | 'none'
  error?: string
}

export interface InspectApplyResult {
  name: string
  action: 'add' | 'remove'
  success: boolean
  error?: string
}

export interface InspectBlock extends ModelBase {
  /** An address or network; empty for a country block. */
  cidr: string
  /** A two-letter country code; empty for a network block. */
  country: string
  reason: string
  rule: string
  origin: 'manual' | 'auto'
  created_by: string
  expires_at?: string | null
}

export interface InspectBlockList {
  blocks: InspectBlock[]
  /** Enabled blocklist sources of the inspection kind. */
  sources: number[]
  /** Whether the GeoLite database is there to block countries. */
  country_db: boolean
  /** Addresses and networks that are never blocked. */
  exceptions: InspectException[]
}

/**
 * An address or network that is never blocked: automatic blocks skip it, and
 * the blocks served to nginx leave it out, even inside a blocked network or
 * country.
 */
export interface InspectException extends ModelBase {
  cidr: string
  reason: string
  created_by: string
}

export interface AddInspectException {
  cidr: string
  reason?: string
}

export interface AddInspectExceptionResult {
  exception: InspectException
  /** The blocks inside the exception, removed since they denied nothing. */
  removed: number
}

export interface AddInspectBlock {
  cidr?: string
  country?: string
  reason?: string
  /** 0 keeps the block until it is removed. */
  minutes?: number
}

/** The kind of the blocklist source that serves the inspection blocks. */
export const INSPECT_BLOCKLIST_KIND = 'inspect'

/** Drops the fields that select nothing, so the query string stays short. */
export function compactFilter(filter: InspectFilter): Record<string, string | number | boolean> {
  const out: Record<string, string | number | boolean> = {}
  for (const [key, value] of Object.entries(filter)) {
    if (value === undefined || value === null || value === '' || value === false)
      continue
    out[key] = value as string | number | boolean
  }
  return out
}

/** The query of a download: the filter, then what to write and how. */
export function exportParams(filter: InspectFilter, options: InspectExportOptions): Record<string, string | number | boolean> {
  const params: Record<string, string | number | boolean> = {
    ...compactFilter(filter),
    // Not "kind", which is the filter on the kind of request.
    table: options.kind,
    format: options.format,
    limit: options.limit,
  }
  if (options.sort) {
    params.sort = options.sort.column
    params.order = options.sort.desc
      ? 'desc'
      : 'asc'
  }
  return params
}

const inspect = {
  getStatus(): Promise<InspectStatus> {
    return http.get('/inspect/status')
  },
  getSnippets(): Promise<InspectSnippets> {
    return http.get('/inspect/snippets')
  },
  getDimensions(): Promise<{ dimensions: InspectDimension[] }> {
    return http.get('/inspect/dimensions')
  },
  getOverview(filter: InspectFilter): Promise<InspectOverview> {
    return http.get('/inspect/overview', {
      params: compactFilter(filter),
    })
  },
  getTimeseries(filter: InspectFilter, bucket?: number): Promise<{ bucket: number, points: InspectPoint[] }> {
    return http.get('/inspect/timeseries', {
      params: {
        ...compactFilter(filter),
        bucket,
      },
    })
  },
  /** With total, also the sums the rows are a share of, for an "Other" slice. */
  getTop(filter: InspectFilter, dimension: InspectDimension, limit = 10, by: InspectTopBy = 'requests', total = false): Promise<InspectTopResult> {
    return http.get('/inspect/top', {
      params: {
        ...compactFilter(filter),
        dimension,
        limit,
        by,
        total: total
          ? 1
          : undefined,
      },
    })
  },
  /** The requests or bytes of the top values of a dimension over time. */
  getSeries(filter: InspectFilter, dimension: InspectDimension, metric: 'requests' | 'bytes' = 'requests', limit = 6): Promise<InspectSeries> {
    return http.get('/inspect/series', {
      params: {
        ...compactFilter(filter),
        dimension,
        metric,
        limit,
      },
    })
  },
  getEvents(filter: InspectFilter, before?: number, limit = 50): Promise<InspectEventPage> {
    return http.get('/inspect/events', {
      params: {
        ...compactFilter(filter),
        before,
        limit,
      },
    })
  },
  /** Events sorted by a column, a page at a time from offset. */
  getSortedEvents(filter: InspectFilter, sort: InspectEventSort, offset = 0, limit = 50): Promise<InspectEventPage> {
    return http.get('/inspect/events', {
      params: {
        ...compactFilter(filter),
        sort: sort.column,
        order: sort.desc
          ? 'desc'
          : 'asc',
        offset,
        limit,
      },
    })
  },
  /**
   * Downloads the stored requests or findings a filter matches, up to limit
   * rows (the server caps it at INSPECT_EXPORT_MAX_ROWS).
   */
  exportRows(filter: InspectFilter, options: InspectExportOptions): Promise<Blob> {
    return http.get('/inspect/export', {
      responseType: 'blob',
      params: exportParams(filter, options),
    })
  },
  getEvent(id: number): Promise<InspectEventDetail> {
    return http.get(`/inspect/events/${id}`)
  },
  getFindings(filter: InspectFilter, before?: number, limit = 50): Promise<{ findings: InspectFindingRow[], next: number }> {
    return http.get('/inspect/findings', {
      params: {
        ...compactFilter(filter),
        before,
        limit,
      },
    })
  },
  getClients(limit = 50): Promise<{ clients: InspectClient[] }> {
    return http.get('/inspect/clients', {
      params: { limit },
    })
  },
  getClient(addr: string): Promise<InspectClient> {
    return http.get(`/inspect/clients/${encodeURIComponent(addr)}`)
  },
  runMaintenance(): Promise<MaintenanceReport> {
    return http.post('/inspect/maintenance')
  },
  purgeData(): Promise<{ message: string }> {
    return http.delete('/inspect/data')
  },
  getSites(): Promise<{ data: InspectFileState[] }> {
    return http.get('/inspect/sites')
  },
  getStreams(): Promise<{ data: InspectFileState[] }> {
    return http.get('/inspect/streams')
  },
  applySites(add: string[], remove: string[]): Promise<{ results: InspectApplyResult[] }> {
    return http.post('/inspect/sites', { add, remove })
  },
  applyStreams(add: string[], remove: string[]): Promise<{ results: InspectApplyResult[] }> {
    return http.post('/inspect/streams', { add, remove })
  },
  getBlocks(): Promise<InspectBlockList> {
    return http.get('/inspect/blocks')
  },
  addBlock(block: AddInspectBlock): Promise<InspectBlock> {
    return http.post('/inspect/blocks', block)
  },
  removeBlock(id: number): Promise<{ message: string }> {
    return http.delete(`/inspect/blocks/${id}`)
  },
  addException(exception: AddInspectException): Promise<AddInspectExceptionResult> {
    return http.post('/inspect/exceptions', exception)
  },
  removeException(id: number): Promise<{ message: string }> {
    return http.delete(`/inspect/exceptions/${id}`)
  },
  liveWebSocketUrl: '/api/inspect/live',
}

export default inspect
