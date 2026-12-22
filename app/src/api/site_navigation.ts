import type { ConfigurationField } from '@/api/plugin'
import type { SiteErrorType, SiteStatusType } from '@/constants/site-status'
import { http } from '@uozi-admin/request'

export interface SiteInfo {
  id: number // primary identifier for API operations
  index: number // stable site index shared with site list records
  health_check_enabled: boolean // whether health check is enabled
  host: string // host:port format
  port: number
  scheme: string // http, https, grpc, grpcs
  display_url: string // computed URL for display
  custom_order: number
  site_name: string // configured site name from the site list
  name: string
  status: SiteStatusType
  status_code: number
  response_time: number
  cert_days_remaining?: number
  favicon_url: string
  favicon_data: string
  title: string
  last_checked: number
  error?: string
  error_type?: SiteErrorType // machine-readable category for `error`
  effective_health_check_enabled: boolean
  health_check_disabled_reason?: 'global' | 'site'
  /** A monitor added by hand for a URL this instance does not serve. */
  external?: boolean
  health_check_config?: {
    click_url?: string
  }
  // Legacy fields for backward compatibility
  url?: string // deprecated, use display_url instead
  health_check_protocol?: string // deprecated, use scheme instead
  host_port?: string // deprecated, use host instead
}

export interface HealthCheckConfig {
  health_check_enabled?: boolean
  check_interval?: number
  timeout?: number
  user_agent?: string
  max_redirects?: number
  follow_redirects?: boolean
  check_favicon?: boolean
  health_check_config?: {
    protocol?: string
    method?: string
    path?: string
    headers?: Record<string, string>
    body?: string
    expected_status?: number[]
    expected_text?: string
    not_expected_text?: string
    validate_ssl?: boolean
    verify_hostname?: boolean
    grpc_service?: string
    grpc_method?: string
    dns_resolver?: string
    source_ip?: string
    client_cert?: string
    client_key?: string
    target_url?: string
    click_url?: string
  }
  health_check_alert?: {
    enabled: boolean
    status_codes: number[]
    network_errors: boolean
    failure_threshold: number
    recovery_enabled: boolean
    cooldown_seconds: number
    external_notify_ids: number[]
  }
  /** A probe kind a plugin provides; absent means the built-in check. */
  probe_kind?: string
  probe_config?: Record<string, string>
  /** Renames or moves a monitor; not valid for a site. */
  monitor?: MonitorTarget
}

/** What a monitor added by hand watches. */
export interface MonitorTarget {
  name: string
  url: string
}

/** A way of checking a site a plugin offers next to the built-in check. */
export interface ProbeKindInfo {
  /** Value stored in probe_kind, e.g. "plugin:tcp-banner". */
  kind: string
  name: string
  plugin_id?: string
  fields: ConfigurationField[]
}

/** The plugin probe kind a health check test runs with. */
export interface HealthCheckTestProbe {
  probe_kind?: string
  probe_config?: Record<string, string>
}

export interface HeaderItem {
  name: string
  value: string
}

export interface EnhancedHealthCheckConfig {
  // Basic settings
  enabled: boolean
  interval: number
  timeout: number
  userAgent: string
  maxRedirects: number
  followRedirects: boolean
  checkFavicon: boolean

  // Protocol settings
  protocol: string
  method: string
  path: string
  headers: HeaderItem[]
  body: string
  targetURL: string
  clickURL: string

  // Response validation
  expectedStatus: number[]
  expectedText: string
  notExpectedText: string
  validateSSL: boolean
  verifyHostname: boolean

  // gRPC settings
  grpcService: string
  grpcMethod: string

  // Advanced settings
  dnsResolver: string
  sourceIP: string
  clientCert: string
  clientKey: string

  // Alert settings
  alertEnabled: boolean
  alertStatusCodes: number[]
  alertNetworkErrors: boolean
  alertFailureThreshold: number
  alertRecoveryEnabled: boolean
  alertCooldownSeconds: number
  externalNotifyIds: number[]

  // Plugin probe kind, empty for the built-in check
  probeKind: string
  probeConfig: Record<string, string>
}

export interface HealthCheckTestConfig {
  protocol: string
  method: string
  path: string
  headers: Record<string, string>
  body: string
  expected_status: number[]
  expected_text: string
  not_expected_text: string
  validate_ssl: boolean
  grpc_service: string
  grpc_method: string
  timeout: number
  target_url: string
}

export interface SiteNavigationResponse {
  data: SiteInfo[]
}

export interface SiteNavigationStatusResponse {
  running: boolean
  enabled: boolean
  concurrency: number
  interval_seconds: number
}

export const siteNavigationApi = {
  // Get all sites for navigation
  getSites(): Promise<SiteNavigationResponse> {
    return http.get('/site_navigation')
  },

  // Get service status
  getStatus(): Promise<SiteNavigationStatusResponse> {
    return http.get('/site_navigation/status')
  },

  // Update sites order
  updateOrder(orderedIds: number[]): Promise<{ message: string }> {
    return http.post('/site_navigation/order', { ordered_ids: orderedIds })
  },

  // Get health check configuration
  getHealthCheck(id: number): Promise<HealthCheckConfig> {
    return http.get(`/site_navigation/health_check/${id}`)
  },

  // Update health check configuration
  updateHealthCheck(id: number, config: HealthCheckConfig): Promise<{ message: string, sync_results: Array<{ node: string, success: boolean, error?: string }> }> {
    return http.post(`/site_navigation/health_check/${id}`, config)
  },

  // Test health check configuration
  testHealthCheck(id: number, config: HealthCheckTestConfig, probe: HealthCheckTestProbe = {}): Promise<{ success: boolean, response_time?: number, error?: string }> {
    return http.post(`/site_navigation/test_health_check/${id}`, { config, ...probe })
  },

  // Add a monitor for a URL this instance does not serve
  createMonitor(target: MonitorTarget): Promise<SiteInfo> {
    return http.post('/site_navigation/monitors', target)
  },

  deleteMonitor(id: number): Promise<void> {
    return http.delete(`/site_navigation/monitors/${id}`)
  },

  // Probe kinds plugins offer next to the built-in check
  getProbeKinds(): Promise<{ data: ProbeKindInfo[] }> {
    return http.get('/site_navigation/probe_kinds')
  },

  // WebSocket URL for real-time updates
  websocketUrl: '/api/site_navigation_ws',
}
