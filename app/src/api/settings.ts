import type { AxiosRequestConfig } from 'axios'
import type { MarketplaceConsentState } from '@/api/plugin_marketplace'
import { http } from '@uozi-admin/request'

export const PROTECTED_VALUE_PLACEHOLDER = '__NGINX_UI_REDACTED__'

export interface AppSettings {
  page_size: number
  jwt_secret: string
}

export interface ServerSettings {
  name?: string
  host: string
  port: number
  run_mode: 'debug' | 'release'
  enable_https: boolean
  ssl_cert: string
  ssl_key: string
  // HTTP/2 and HTTP/3 protocol support (fixed priority: h3->h2->h1)
  enable_h2: boolean
  enable_h3: boolean
}

// Read-only: the listener can only be changed in app.ini or by environment
// variables, because switching it requires a full stop and start.
export interface ListenerSettings {
  unix_socket: string
  socket_mode: string
}

export interface DatabaseSettings {
  name: string
}

export interface AuthSettings {
  mfa_required: boolean
  mfa_required_for_sso: boolean
  ip_white_list: string[]
  ban_threshold_minutes: number
  max_attempts: number
}

export interface CasdoorSettings {
  endpoint: string
  client_id: string
  client_secret: string
  certificate_path: string
  organization: string
  application: string
  redirect_uri: string
}

export interface CertSettings {
  email: string
  ca_dir: string
  renewal_interval: number
  /** Also renews a certificate this many days after it was issued, 0 is off. */
  renew_after_issuance_days: number
  http_challenge_port: string
}

export interface HTTPSettings {
  github_proxy: string
  http_proxy: string
  insecure_skip_verify: boolean
}

export interface LogrotateSettings {
  enabled: boolean
  cmd: string
  interval: number
}

export interface InspectSettings {
  enabled: boolean
  /** Protected: set in app.ini only. */
  listen_address: string
  /** Protected: set in app.ini only. */
  database_path: string
  retention_hours: number
  finding_retention_days: number
  max_database_mb: number
  max_events_per_second: number
  capture_headers: string[]
  capture_request_body: boolean
  max_body_bytes: number
  country_lookup: boolean
  mode: 'observe' | 'enforce'
  auto_block_score: number
  auto_block_minutes: number
}

export interface SiteCheckSettings {
  enabled: boolean
  concurrency: number
  interval_seconds: number
}

export interface UpstreamCheckSettings {
  enabled: boolean
  interval_seconds: number
}

export interface NginxSettings {
  access_log_path: string
  error_log_path: string
  config_dir: string
  config_path: string
  sbin_path: string
  log_dir_white_list: string[]
  pid_path: string
  test_config_cmd: string
  reload_cmd: string
  restart_cmd: string
  stub_status_port: number
  container_name: string
  maintenance_dir?: string
  maintenance_template?: string
  maintenance_host?: string
  maintenance_bypass_ip?: string
  listen_ipv4?: string
  listen_ipv6?: string
  host_mode?: string

  // Host-via-SSH mode fields
  host_address?: string
  host_user?: string
  host_access_mode?: 'sftp' | 'mounted'
  host_key_source?: 'generated' | 'existing' | 'provided'
  host_private_key_path?: string
  host_known_hosts_path?: string
  host_sudo_prefix?: string
  host_service_manager?: 'systemd' | 'launchd'
  host_systemd_unit_name?: string
  host_systemctl_path?: string
  host_launchd_service?: string
  host_launchctl_path?: string
  host_config_dir?: string
  host_log_dir?: string
}

export interface ListenCandidate {
  address: string
  interface: string
  family: 'ipv4' | 'ipv6'
}

export interface ListenCandidates {
  /** False when Nginx runs on another machine, so no address is offered. */
  detected: boolean
  in_container: boolean
  addresses: ListenCandidate[]
}

export type NginxControlMode = 'local' | 'external_container' | 'host_via_ssh'

export interface NginxControlSettings {
  mode: NginxControlMode
  container_name: string
  host_address?: string
  host_user?: string
  host_access_mode?: 'sftp' | 'mounted'
  host_key_source?: 'generated' | 'existing' | 'provided'
  host_private_key_path?: string
  host_known_hosts_path?: string
  host_sudo_prefix?: string
  host_service_manager?: 'systemd' | 'launchd'
  host_systemd_unit_name?: string
  host_systemctl_path?: string
  host_launchd_service?: string
  host_launchctl_path?: string
  host_config_dir?: string
  host_log_dir?: string
  sbin_path?: string
  pid_path?: string
  config_dir?: string
  config_path?: string
  access_log_path?: string
  error_log_path?: string
}

export interface NginxLogSettings {
  indexing_enabled: boolean
  index_path: string
  index_custom_mmdb: string
  geo_map_path: string
  /** Minutes between two incremental indexing runs, 0 uses the default. */
  incremental_index_interval?: number
  /** Log groups indexed at the same time, 0 derives it from the CPU budget. */
  max_concurrent_index_tasks?: number
}

export interface NodeSettings {
  name: string
  secret: string
  instance_id: string
  skip_installation: boolean
  demo: boolean
  icp_number: string
  public_security_number: string
}

export interface OpenaiSettings {
  provider: string
  model: string
  base_url: string
  proxy: string
  token: string
  api_type: string
  enable_code_completion: boolean
  code_completion_model: string
}

export interface TerminalSettings {
  start_cmd: string
}

export interface WebauthnSettings {
  rp_display_name: string
  rpid: string
  rp_origins: string[]
}

export interface BannedIP {
  ip: string
  attempts: number
  expired_at: string
}

export interface OIDCSettings {
  client_id: string
  client_secret: string
  endpoint: string
  redirect_uri: string
  scopes: string
  identifier: string
  trust_unverified_email: boolean
  auto_create_user: boolean
  groups_claim: string
  allowed_groups: string[]
  admin_groups: string[]
}

export interface PluginSettings {
  enabled: boolean
  dir: string
  default_sync_policy: string
  marketplace_enabled: boolean
  /** Answer to the marketplace disclosure, read only: the settings save never writes it. */
  marketplace_consent?: MarketplaceConsentState
  marketplace_sources: string[]
  trusted_public_keys: string[]
  allow_community_plugins: boolean
  allow_insecure_download_url: boolean
  allow_uploads: boolean
  auto_update: boolean
  /** Allows installing unsigned packages, off by default. */
  developer_mode: boolean
  /** Memory limit of every plugin process in MiB, 0 means unlimited. */
  memory_limit_mb: number
  /** CPU limit of every plugin process in percent of one core, 0 means unlimited. */
  cpu_percent: number
  /** cgroup v2 mount point the limits are enforced under, read only. */
  cgroup_root: string
  /** Whether the resource limits apply on this system, read only. */
  resource_limits_supported?: boolean
}

export interface Settings {
  app: AppSettings
  server: ServerSettings
  listener?: ListenerSettings
  database: DatabaseSettings
  auth: AuthSettings
  casdoor: CasdoorSettings
  oidc: OIDCSettings
  cert: CertSettings
  http: HTTPSettings
  logrotate: LogrotateSettings
  nginx: NginxSettings
  nginx_log: NginxLogSettings
  node: NodeSettings
  openai: OpenaiSettings
  terminal: TerminalSettings
  webauthn: WebauthnSettings
  site_check: SiteCheckSettings
  upstream_check: UpstreamCheckSettings
  /** Optional so a payload without it keeps the stored values. */
  inspect?: InspectSettings
  /** Optional so a payload without it keeps the stored values. */
  plugin?: PluginSettings
}

// Sections the server saves on their own through POST /settings/:section.
export const SAVABLE_SETTINGS_SECTIONS = [
  'app',
  'server',
  'auth',
  'cert',
  'http',
  'node',
  'openai',
  'logrotate',
  'nginx',
  'oidc',
  'site_check',
  'upstream_check',
  'inspect',
  'plugin',
] as const satisfies readonly (keyof Settings)[]

export type SavableSettingsSection = typeof SAVABLE_SETTINGS_SECTIONS[number]

const settings = {
  get(config?: AxiosRequestConfig): Promise<Settings> {
    return http.get('/settings', config)
  },
  get_protected_value<T = string>(path: string): Promise<{ value: T }> {
    return http.get('/settings/protected', {
      params: { path },
    })
  },
  save(data: Settings, config?: AxiosRequestConfig): Promise<Settings> {
    return http.post('/settings', data, config)
  },
  saveSection<S extends SavableSettingsSection>(
    section: S,
    data: Settings[S],
    config?: AxiosRequestConfig,
  ): Promise<Settings[S]> {
    return http.post(`/settings/${section}`, data, config)
  },
  saveNginxControl(data: NginxControlSettings, config?: AxiosRequestConfig): Promise<NginxControlSettings> {
    return http.post('/settings/nginx/control', data, config)
  },
  saveNginxPrivateKey(privateKey: string): Promise<{ private_key_path: string, public_key: string }> {
    return http.post('/settings/nginx/private-key', {
      private_key: privateKey,
    }, {
      skipErrHandling: true,
    })
  },
  /** Interface addresses offered for the listen address settings. */
  get_listen_candidates(): Promise<ListenCandidates> {
    return http.get('/settings/nginx/listen_candidates')
  },
  /** Name of this server, even while a remote node is selected. */
  get_server_name(): Promise<{ name: string }> {
    return http.get('/settings/server/name', { skipNodeProxy: true })
  },
  get_banned_ips(): Promise<BannedIP[]> {
    return http.get('/settings/auth/banned_ips')
  },
  remove_banned_ip(ip: string) {
    return http.delete('/settings/auth/banned_ip', {
      data: { ip },
    })
  },
}

export default settings
