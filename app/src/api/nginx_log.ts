import { extendCurdApi, http, useCurdApi } from '@uozi-admin/request'

export interface NginxLogData {
  type?: string
  path?: string
  name?: string
  config_file?: string
  index_status?: string
  last_modified?: number
  last_indexed?: number
  index_start_time?: number
  index_duration?: number
  is_compressed?: boolean
  has_timerange?: boolean
  timerange_start?: number
  timerange_end?: number
  document_count?: number
  // Enhanced status tracking fields
  error_message?: string
  error_time?: number
  retry_count?: number
  queue_position?: number
  partial_offset?: number
}

export interface LogListResponse {
  data: NginxLogData[]
  summary?: {
    total_files?: number
    indexed_files?: number
    indexing_files?: number
    document_count?: number
  }
}

export interface DefaultLogDir {
  access_log_dir: string
  access_log_path?: string
  error_log_path?: string
}

export interface AnalyticsRequest {
  path: string
  start_time?: number
  end_time?: number
  limit?: number
}

export interface AccessLogEntry {
  timestamp: number
  ip: string
  method: string
  region_code: string
  province: string
  city: string
  c1?: string
  c2?: string
  c3?: string
  c4?: string
  ip_location_label?: string
  path: string
  protocol: string
  status: number
  bytes_sent: number
  referer: string
  user_agent: string
  browser: string
  browser_version: string
  os: string
  os_version: string
  device_type: string
  request_time?: number
  upstream_time?: number
  raw: string
}

// nginx error log severities, from least to most severe
export type ErrorLogLevel = 'debug' | 'info' | 'notice' | 'warn' | 'error' | 'crit' | 'alert' | 'emerg'

// An entry of an error log search. The request parts are only present when
// nginx logged the line while handling a request.
export interface ErrorLogEntry {
  timestamp: number
  level: ErrorLogLevel | string
  ip?: string
  method?: string
  path?: string
  referer?: string
  raw: string
  message?: string
  pid?: number
  connection?: number
  server?: string
  upstream?: string
  host?: string
  request?: string
  file_path?: string
  main_log_path?: string
  ip_location_label?: string
}

export interface LogStats {
  total_requests: number
  unique_ips: number
  avg_request_time: number
  total_bytes: number
  error_rate: number
  date_range: string
}

export interface IPStat {
  ip: string
  country: string
  requests: number
  bytes: number
}

export interface PathStat {
  path: string
  requests: number
  avg_time: number
  bytes: number
}

export interface StatusStat {
  status: number
  requests: number
}

export interface CountryStat {
  country: string
  requests: number
}

export interface BrowserStat {
  browser: string
  version: string
  requests: number
}

export interface OSStat {
  os: string
  version: string
  requests: number
}

export interface DeviceStat {
  device_type: string
  requests: number
}

export interface LogAnalyticsResponse {
  entries: AccessLogEntry[]
  stats: LogStats
  top_ips: IPStat[]
  top_paths: PathStat[]
  status_distribution: StatusStat[]
  countries: CountryStat[]
  browsers: BrowserStat[]
  os_stats: OSStat[]
  devices: DeviceStat[]
}

export interface SearchFilters {
  query: string
  ip: string
  method: string
  status: string[]
  path: string
  user_agent: string
  referer: string
  browser: string[]
  os: string[]
  device: string[]
}

export interface AdvancedSearchRequest {
  start_time?: number
  end_time?: number
  query?: string
  ip?: string
  method?: string
  status?: number[]
  path?: string
  user_agent?: string
  referer?: string
  browser?: string
  os?: string
  device?: string
  // Error log severities, comma separated
  level?: string
  limit?: number
  offset?: number
  sort_by?: string
  sort_order?: string
  log_path?: string
}

export interface SummaryStats {
  uv: number // Unique Visitors (unique IPs)
  pv: number // Page Views (total requests)
  total_traffic: number // Total bytes sent
  unique_pages: number // Unique pages visited
  avg_traffic_per_pv: number // Average traffic per page view
  traffic_approximate: boolean // Traffic was extrapolated because the match set exceeded the scan budget
}

// A part of the search box that looked like a filter but was searched as text
export interface QuerySyntaxWarning {
  token: string
  reason: 'unknown_field' | 'invalid_value' | 'unterminated_quote'
}

export interface AdvancedSearchResponse<T = AccessLogEntry> {
  entries: T[]
  total: number
  took: number
  query: string
  summary: SummaryStats
  query_warnings?: QuerySyntaxWarning[]
}

export interface PreflightResponse {
  available: boolean
  index_status: string
  message?: string
  time_range?: {
    start: number
    end: number
  }
  file_info?: {
    exists: boolean
    readable: boolean
    size?: number
    last_modified?: number
  }
}

// Index status related interfaces
export interface FileStatus {
  path: string
  last_modified: number
  last_indexed: number
  is_compressed: boolean
  has_timerange: boolean
  timerange_start?: number
  timerange_end?: number
}

export interface IndexStatus {
  document_count: number
  log_paths: string[]
  log_paths_count: number
  total_files: number
  files: FileStatus[]
}

// Dashboard analytics interfaces
export interface DashboardRequest {
  log_path?: string
  start_date?: string // Format: YYYY-MM-DD
  end_date?: string // Format: YYYY-MM-DD
  timezone?: string // IANA time zone the dates are local to; UTC when omitted
}

export interface HourlyStats {
  hour: number
  uv: number
  pv: number
  timestamp: number
}

export interface DailyStats {
  date: string
  uv: number
  pv: number
  timestamp: number
}

export interface URLStats {
  url: string
  visits: number
  percent: number
}

export interface BrowserStats {
  browser: string
  count: number
  percent: number
}

export interface OSStats {
  os: string
  count: number
  percent: number
}

export interface DeviceStats {
  device: string
  count: number
  percent: number
}

export interface DashboardSummary {
  total_uv: number
  total_pv: number
  total_traffic: number // Total bytes sent over the queried range
  avg_daily_uv: number
  avg_daily_pv: number
  peak_hour: number
  peak_hour_traffic: number
  avg_qps: number // Requests per second across the queried range
  peak_qps: number // Busiest minute of the range, expressed per second
}

export interface DashboardAnalytics {
  hourly_stats: HourlyStats[]
  daily_stats: DailyStats[]
  top_urls: URLStats[]
  browsers: BrowserStats[]
  operating_systems: OSStats[]
  devices: DeviceStats[]
  summary: DashboardSummary
}

// Traffic of one upstream server
export interface UpstreamServerStats {
  address: string
  requests: number
  server_errors: number
  client_errors: number
  bytes: number
  // Seconds; null when no response time was recorded
  avg_response_time: number | null
  max_response_time: number | null
}

export interface UpstreamStatsRequest {
  log_path?: string
  start_time?: number
  end_time?: number
}

export interface UpstreamStats {
  indexing_enabled: boolean
  logs: {
    path: string
    name: string
    records_upstream: boolean
  }[]
  // A log_format directive that records the upstream servers
  log_format: string
  log_format_name: string
  requests: number
  servers: UpstreamServerStats[]
}

export interface WorldMapData {
  code: string
  value: number
  percent: number
  region?: string
  province?: string
  city?: string
  isp?: string
}

// ECharts GeoJSON map data type
export interface EChartsMapData {
  features: Array<{
    type: string
    properties: Record<string, unknown>
    geometry: Record<string, unknown>
  }>
  [key: string]: unknown
}

export interface CityData {
  name: string
  value: number
  percent: number
}

export interface ChinaMapData {
  name: string
  value: number
  percent: number
  cities?: CityData[]
}

export interface ChinaCityMapRequest extends AnalyticsRequest {
  province: string
}

export interface GeoStats {
  region_code: string
  country: string
  province?: string
  city?: string
  count: number
  percent: number
}

const nginx_log = extendCurdApi(useCurdApi('/nginx_logs'), {
  list(params?: Pick<NginxLogData, 'type' | 'name' | 'path'>): Promise<LogListResponse> {
    return http.get('/nginx_logs', { params })
  },

  page(page = 0, data: NginxLogData | undefined = undefined) {
    return http.post(`/nginx_log/page?page=${page}`, data)
  },

  analytics(data: AnalyticsRequest): Promise<LogAnalyticsResponse> {
    return http.post('/nginx_log/analytics', data)
  },

  search(data: AdvancedSearchRequest): Promise<AdvancedSearchResponse> {
    return http.post('/nginx_log/search', data)
  },

  // The same search for an error log, whose entries have their own shape
  searchErrorLog(data: AdvancedSearchRequest): Promise<AdvancedSearchResponse<ErrorLogEntry>> {
    return http.post('/nginx_log/search', data)
  },

  getPreflight(logPath?: string): Promise<PreflightResponse> {
    const params = logPath
      ? { log_path: logPath }
      : {}
    return http.get('/nginx_log/preflight', { params })
  },

  // Index management APIs
  rebuildIndex(): Promise<{ message: string }> {
    return http.post('/nginx_log/index/rebuild')
  },

  rebuildFileIndex(path: string): Promise<{ message: string }> {
    return http.post('/nginx_log/index/rebuild', { path })
  },

  // Dashboard analytics API
  getDashboardAnalytics(data: DashboardRequest): Promise<DashboardAnalytics> {
    return http.post('/nginx_log/dashboard', data)
  },

  getUpstreamStats(params: UpstreamStatsRequest): Promise<UpstreamStats> {
    return http.get('/nginx_log/upstreams', { params })
  },

  // Geographic analytics APIs
  getWorldMapData(data: AnalyticsRequest): Promise<{ data: WorldMapData[] }> {
    return http.post('/nginx_log/geo/world', data)
  },

  getChinaMapData(data: AnalyticsRequest): Promise<{ data: ChinaMapData[] }> {
    return http.post('/nginx_log/geo/china', data)
  },

  getChinaCityMapData(data: ChinaCityMapRequest): Promise<{ data: CityData[], top_data?: CityData[], custom_mmdb_mode?: boolean }> {
    return http.post('/nginx_log/geo/china/city', data)
  },

  getGeoStats(data: AnalyticsRequest): Promise<{ stats: GeoStats[] }> {
    return http.post('/nginx_log/geo/stats', data)
  },

  // Advanced indexing settings APIs
  enableAdvancedIndexing(): Promise<{ message: string }> {
    return http.post('/nginx_log/settings/advanced_indexing/enable')
  },

  disableAdvancedIndexing(): Promise<{ message: string }> {
    return http.post('/nginx_log/settings/advanced_indexing/disable')
  },

  getAdvancedIndexingStatus(): Promise<{ enabled: boolean }> {
    return http.get('/nginx_log/settings/advanced_indexing/status')
  },

  // Directory nginx writes its default access log to, used to propose a
  // per-site access_log path that is already inside the log whitelist, and
  // the default log files a site without its own log directive falls back to
  getDefaultLogDir(): Promise<DefaultLogDir> {
    return http.get('/nginx_log/default_log_dir')
  },
})

export default nginx_log
