import { http } from '@uozi-admin/request'

export interface UpstreamStatus {
  online: boolean
  latency: number
  /** Plugin probe kind behind the result; absent for the built-in connect. */
  probe_kind?: string
  /** What the probe reported. */
  message?: string
  /** The check could not run, as opposed to a server that is down. */
  check_failed?: boolean
}

export interface UpstreamAvailabilityResponse {
  results: Record<string, UpstreamStatus>
  targets: Array<{
    host: string
    port: string
    type: string
    config_path: string
    last_seen: string
  }>
  last_update_time: string
  target_count: number
}

export interface SocketInfo {
  socket: string
  host: string
  port: string
  type: string
  is_consul: boolean
  upstream_name: string
  last_check: string
  status: UpstreamStatus | null
  enabled: boolean
  probe_kind: string
}

export interface SocketListResponse {
  data: SocketInfo[]
  global_health_check_enabled: boolean
}

export interface UpstreamHealthCheckStatusResponse {
  enabled: boolean
  interval_seconds: number
}

/** How a server is checked. */
export interface SocketConfig {
  socket: string
  enabled: boolean
  probe_kind?: string
  probe_config?: Record<string, string>
  probe_interval?: number
  probe_timeout?: number
}

export interface UpdateSocketConfigRequest {
  enabled: boolean
  /** Left out, the check stays as it is. An empty kind is the built-in connect. */
  probe?: {
    kind: string
    config?: Record<string, string>
    interval?: number
    timeout?: number
  }
}

export type UpstreamMethod = '' | 'least_conn' | 'ip_hash' | 'hash' | 'random'

export interface ManagedUpstreamServer {
  address: string
  weight?: number | null
  max_fails?: number | null
  fail_timeout?: string
  backup: boolean
  down: boolean
  // Takes only the clients session persistence already bound to it.
  drain: boolean
  // Server parameters the form does not model, kept for round trips.
  params?: string
  // Key of the availability results for this server, resolved by the backend
  // the same way the health checker registers it (`web.internal` ->
  // `web.internal:80`). Only present on responses; empty when the server is
  // never probed.
  socket?: string
}

// Session persistence through a cookie nginx sets: `sticky cookie`.
export interface UpstreamSticky {
  cookie: string
  // An nginx time or "max"; empty ends the cookie with the browser session.
  expires?: string
  domain?: string
  path?: string
  httponly: boolean
  secure: boolean
  samesite?: '' | 'strict' | 'lax' | 'none'
}

export interface ManagedUpstream {
  name: string
  method: UpstreamMethod
  hash_key?: string
  consistent: boolean
  keepalive: number
  // Shared memory zone named after the group: `zone <name> <zone_size>;`
  zone: boolean
  zone_size?: string
  servers: ManagedUpstreamServer[]
  // Looks up the domains of the servers while nginx runs, with the DNS servers
  // in `resolver`.
  resolve?: boolean
  resolver?: string
  // Absent when session persistence is off.
  sticky?: UpstreamSticky
  extra_directives?: string
}

// The nodes a group syncs to. They are the deploy targets of its file; leaving
// them out of a save keeps the stored ones.
export interface ManagedUpstreamSyncRequest {
  sync_node_ids?: number[]
  sync_overwrite?: boolean
}

export interface UpstreamReference {
  type: 'site' | 'config'
  name: string
  path: string
}

export interface ManagedUpstreamDetail extends ManagedUpstream {
  path: string
  content: string
  references: UpstreamReference[]
  // Only present on a single group, not in the list.
  sync_node_ids?: number[]
  sync_overwrite?: boolean
  // Nodes the group also reaches because its directory is deployed to them.
  inherited_sync_node_ids?: number[]
  // "ingress:<name>" when an ingress generates the group; its next apply
  // overwrites changes, so the API refuses them unless forced.
  managed_by?: string
}

export type UpstreamSourceType = 'managed' | 'site' | 'stream' | 'config'

// The file an upstream block lives in: a site or stream name, the managed
// group name, or a path relative to the nginx configuration directory.
export interface UpstreamSource {
  type: UpstreamSourceType
  name: string
}

// State of one `server` line of an upstream block.
export interface UpstreamServerState {
  address: string
  // host:port key of the availability results
  socket: string
  down: boolean
  drain: boolean
  backup: boolean
  weight?: number
  params?: string
}

export interface UpstreamGroupState {
  name: string
  config_path: string
  source: UpstreamSource
  servers: UpstreamServerState[]
  // Parameters of the block's zone directive as written, for example
  // `backend 64k` or `shared`; absent when the block has none.
  zone?: string
}

export interface ExternalUpstream extends UpstreamGroupState {
  // Set when the file could not be read back; its servers cannot be toggled.
  read_only: boolean
}

export interface UpstreamServerStateRequest {
  upstream: string
  config_path: string
  address: string
  enabled: boolean
}

export interface ManagedUpstreamListResponse {
  data: ManagedUpstreamDetail[]
  external: ExternalUpstream[]
  dir: string
  // False when nginx is too old for session persistence and drain mode.
  // Absent from a node that runs an older Nginx UI, which has neither.
  sticky_supported?: boolean
  // False when nginx is too old to look up servers while it runs. Absent from
  // a node that runs an older Nginx UI.
  resolve_supported?: boolean
  // DNS servers of the machine or container nginx runs on; empty when they are
  // unknown, for example because nginx runs in another container.
  system_resolver?: string
  // Nodes a new group reaches without choosing any.
  inherited_sync_node_ids?: number[]
}

export interface ConvertSiteUpstreamRequest {
  site: string
  upstream: string
  // Shared memory zone for a block that declares none; omitted means on. A
  // block with a zone directive of its own keeps it either way.
  zone?: boolean
  zone_size?: string
}

export interface UpstreamPreviewResponse {
  content: string
  file_name: string
}

// `?force=1` lets a request change an upstream generated by an ingress anyway.
function forceConfig(force?: boolean) {
  return force
    ? {
        params: { force: 1 },
      }
    : undefined
}

const upstream = {
  // HTTP GET interface to get all upstream availability results
  getAvailability(): Promise<UpstreamAvailabilityResponse> {
    return http.get('/upstream/availability')
  },

  // WebSocket URL for real-time availability updates
  availabilityWebSocketUrl: '/api/upstream/availability_ws',

  // Get all sockets with their configuration and health status
  getSocketList(): Promise<SocketListResponse> {
    return http.get('/upstream/sockets')
  },

  getHealthCheckStatus(): Promise<UpstreamHealthCheckStatusResponse> {
    return http.get('/upstream/health_check/status')
  },

  getSocketConfig(socket: string): Promise<SocketConfig> {
    return http.get(`/upstream/socket/${encodeURIComponent(socket)}`)
  },

  // Update socket configuration
  updateSocketConfig(socket: string, data: UpdateSocketConfigRequest) {
    return http.put(`/upstream/socket/${encodeURIComponent(socket)}`, data)
  },

  // Standalone upstream groups managed by Nginx UI (conf.d/upstream-<name>.conf)
  getManagedList(): Promise<ManagedUpstreamListResponse> {
    return http.get('/upstreams')
  },

  getManaged(name: string): Promise<ManagedUpstreamDetail> {
    return http.get(`/upstreams/${encodeURIComponent(name)}`)
  },

  createManaged(data: ManagedUpstream & ManagedUpstreamSyncRequest): Promise<ManagedUpstreamDetail> {
    return http.post('/upstreams', data)
  },

  updateManaged(name: string, data: ManagedUpstream & ManagedUpstreamSyncRequest, force?: boolean): Promise<ManagedUpstreamDetail> {
    return http.post(`/upstreams/${encodeURIComponent(name)}`, data, forceConfig(force))
  },

  deleteManaged(name: string, force?: boolean) {
    return http.delete(`/upstreams/${encodeURIComponent(name)}`, forceConfig(force))
  },

  // Switch one server of any upstream block on or off (`down` parameter). The
  // file is saved like its own editor saves it: nginx -t, reload, rollback.
  setServerState(data: UpstreamServerStateRequest): Promise<UpstreamGroupState> {
    return http.post('/upstream/server_state', data)
  },

  // Move an upstream block defined inside a site file into a managed group of
  // the same name. The group file and the site are applied together: one
  // nginx -t and reload, both files restored on failure.
  convertSiteUpstream(data: ConvertSiteUpstreamRequest): Promise<ManagedUpstreamDetail> {
    return http.post('/upstream/convert', data)
  },

  // Validation errors are shown inline by the form, so the global error toast
  // is skipped here.
  previewManaged(data: ManagedUpstream): Promise<UpstreamPreviewResponse> {
    return http.post('/upstream/preview', data, { skipErrHandling: true })
  },
}

export default upstream
