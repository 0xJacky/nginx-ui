import type { CosyError, HttpConfig } from '@/lib/http/types'
import { http } from '@uozi-admin/request'

export interface NgxConfig {
  file_name?: string
  name: string
  root_block?: 'http' | 'stream'
  root_block_comments?: string
  upstreams?: NgxUpstream[]
  servers: NgxServer[]
  custom?: string
  trailing_comments?: string
  outer_trailing_comments?: string
}

export interface NgxServer {
  directives?: NgxDirective[]
  locations?: NgxLocation[]
  comments?: string
  trailing_comments?: string
}

export interface NgxUpstream {
  name: string
  directives: NgxDirective[]
  comments?: string
  trailing_comments?: string
}

export interface NgxDirective {
  idx?: number
  directive: string
  params: string
  comments?: string
}

export interface NgxLocation {
  path: string
  content: string
  comments: string
}

export type DirectiveMap = Record<string, { links: string[] }>

export interface ProxyCacheConfig {
  enabled: boolean
  path: string
  levels: string
  use_temp_path: string
  keys_zone: string
  inactive: string
  max_size: string
  min_free: string
  manager_files: string
  manager_sleep: string
  manager_threshold: string
  loader_files: string
  loader_sleep: string
  loader_threshold: string
  purger: string
  purger_files: string
  purger_sleep: string
  purger_threshold: string
  // Zone name of the proxy_cache_path these settings were read from, or that
  // the dialog last wrote them to. It tells the server which directive to update.
  loaded_zone?: string
}

export interface NginxPerformanceInfo {
  active: number // Number of active connections
  accepts: number // Total number of accepted connections
  handled: number // Total number of handled connections
  requests: number // Total number of requests
  reading: number // Number of connections reading request data
  writing: number // Number of connections writing response data
  waiting: number // Number of idle connections waiting for requests
  workers: number // Number of worker processes
  master: number // Number of master processes
  cache: number // Number of cache manager processes
  other: number // Number of other Nginx-related processes
  cpu_usage: number // CPU usage percentage
  memory_usage: number // Memory usage in MB
  worker_processes: number // worker_processes configuration
  worker_connections: number // worker_connections configuration
  process_mode: string // Worker process configuration mode: 'auto' or 'manual'
}

export interface NginxConfigInfo {
  worker_processes: string
  worker_connections: number
  process_mode: string
  keepalive_timeout: string
  gzip: string
  gzip_min_length: number
  gzip_comp_level: number
  client_max_body_size: string
  server_names_hash_bucket_size: string
  client_header_buffer_size: string
  client_body_buffer_size: string
  proxy_cache: ProxyCacheConfig
}

export interface NginxPerfOpt {
  worker_processes: string
  worker_connections: string
  keepalive_timeout: string
  gzip: string
  gzip_min_length: string
  gzip_comp_level: string
  client_max_body_size: string
  server_names_hash_bucket_size: string
  client_header_buffer_size: string
  client_body_buffer_size: string
  proxy_cache: ProxyCacheConfig
}

export interface NgxModule {
  name: string
  params?: string
  dynamic: boolean
  loaded: boolean
}

export interface NgxTestResult {
  message: string
  level: number
  namespace_id?: number
  site_count?: number
  stream_count?: number
  test_scope?: 'global' | 'namespace_sandbox'
  sandbox_status?: 'ok' | 'skipped' | 'failed'
  sandbox_reason?: 'remote_namespace' | 'separate_container' | 'custom_test_command'
  error_category?: 'missing_include' | 'sandbox_build_error' | 'syntax_error' | 'nginx_runtime_error'
}

export type NginxControlOperationState = 'running' | 'succeeded' | 'failed'

export interface NginxControlOperation {
  id: string
  action: 'restart' | 'reload'
  state: NginxControlOperationState
  started_at: string
  finished_at?: string
  message?: string
  level: number
  exit_code?: number
  // Set for a failure that has a translation; message is its English text.
  error?: CosyError
}

export interface NginxStatusResponse {
  running: boolean
  message: string
  level: number
  control?: NginxControlOperation
}

export interface NginxPerformanceResponse {
  running: boolean
  stub_status_enabled: boolean
  info: NginxPerformanceInfo
  error?: string
  message?: string
}

export interface NginxRestartResponse {
  message: string
  control: NginxControlOperation
}

const ngx = {
  build_config(ngxConfig: NgxConfig) {
    return http.post('/ngx/build_config', ngxConfig)
  },

  tokenize_config(content: string) {
    return http.post('/ngx/tokenize_config', { content })
  },

  format_code(content: string) {
    return http.post('/ngx/format_code', { content })
  },

  status(config?: HttpConfig): Promise<NginxStatusResponse> {
    return http.get('/nginx/status', config)
  },

  detail_status(): Promise<NginxPerformanceResponse> {
    return http.get('/nginx/detail_status')
  },

  toggle_stub_status(enable: boolean): Promise<{ stub_status_enabled: boolean, error: string }> {
    return http.post('/nginx/stub_status', { enable })
  },

  reload() {
    return http.post('/nginx/reload')
  },

  restart(operationId: string, config?: HttpConfig): Promise<NginxRestartResponse> {
    return http.post('/nginx/restart', { operation_id: operationId }, config)
  },

  test(): Promise<NgxTestResult> {
    return http.post('/nginx/test')
  },

  test_namespace(namespace_id?: number): Promise<NgxTestResult> {
    return http.post('/nginx/test_namespace', { namespace_id })
  },

  get_directives(): Promise<DirectiveMap> {
    return http.get('/nginx/directives')
  },

  get_performance(): Promise<NginxConfigInfo> {
    return http.get('/nginx/performance')
  },

  update_performance(params: NginxPerfOpt): Promise<NginxConfigInfo> {
    return http.post('/nginx/performance', params)
  },

  get_modules(): Promise<NgxModule[]> {
    return http.get('/nginx/modules')
  },

  refresh_modules(): Promise<{ message: string, modules: NgxModule[] }> {
    return http.post('/nginx/modules/refresh')
  },
}

export default ngx
