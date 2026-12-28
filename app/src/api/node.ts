import type { SyncScope, SyncTask } from '@/api/cluster_sync'
import type { GetListResponse, ModelBase } from '@/api/curd'
import { extendCurdApi, http, useCurdApi } from '@uozi-admin/request'

export interface Node extends ModelBase {
  name: string
  url: string
  status: boolean
  enabled: boolean
  /** Whether the controller may install plugins on this node automatically. */
  accept_plugin_sync: boolean
  auth_method: 'legacy_secret' | 'paired_ed25519'
  /** Only ever the redaction sentinel; reveal the real value with getSecret. */
  legacy_secret?: string
  has_credential: boolean
  credential_status: 'active' | 'unpaired' | 'rotating' | 'revoked'
  last_credential_use_at?: string
  auth_upgrade_status?: 'pending' | 'in_progress' | 'waiting_target' | 'failed' | 'completed' | 'paused'
  auth_upgrade_step?: 'queued' | 'request' | 'verify' | 'persist' | 'completed'
  auth_upgrade_attempt_count: number
  auth_upgrade_attempted_at?: string
  auth_upgrade_next_retry_at?: string
  auth_upgrade_completed_at?: string
  auth_upgrade_error_code?: 'target_unsupported' | 'timeout' | 'connection_failed' | 'authentication_rejected' | 'target_rejected' | 'target_redirected' | 'invalid_response' | 'invalid_confirmation' | 'persistence_failed' | 'missing_legacy_secret' | 'internal'
  auth_upgrade_error?: string
  response_at?: string
  connection_error?: string
  connection_error_code?: 'clock_skew'
  connection_error_at?: string
}

export interface NodeStatus {
  avg_load: {
    load1: number
    load5: number
    load15: number
  }
  cpu_percent: number
  memory_percent: number
  disk_percent: number
  network: {
    name: string
    bytesSent: number
    bytesRecv: number
    packetsSent: number
    packetsRecv: number
    errin: number
    errout: number
    dropin: number
    dropout: number
    fifoin: number
    fifoout: number
  }
  status: boolean
  response_at?: string
  upstream_status_map: {
    [key: string]: {
      online: boolean
      latency: number
    }
  }
}

export interface NodeInfo {
  node_runtime_info: {
    os: string
    arch: string
    ex_path: string
    cur_version: string
    in_docker: boolean
  }
  version: string
  cpu_num: number
  memory_total: string
  disk_total: string
}

export interface AnalyticNode extends Node, NodeInfo, NodeStatus {
}

const baseUrl = '/nodes'

function reloadNginx(nodeIds: number[]) {
  return http.post('/nodes/reload_nginx', { node_ids: nodeIds })
}

function restartNginx(nodeIds: number[]) {
  return http.post('/nodes/restart_nginx', { node_ids: nodeIds })
}

/**
 * Starts pushing the local configurations, sites and streams to the given nodes
 * in the background.
 */
function syncConfigs(nodeIds: number[], scope: SyncScope = {}) {
  return http.post<SyncTask>(`${baseUrl}/sync`, { node_ids: nodeIds, ...scope })
}

async function getEveryPage(params: { enabled?: boolean }, config: { skipNodeProxy?: boolean, skipErrHandling?: boolean }) {
  const nodes: AnalyticNode[] = []

  for (let page = 1; ; page++) {
    const response = await http.get<GetListResponse<AnalyticNode>>(baseUrl, {
      ...config,
      params: { ...params, page, page_size: 100 },
    })
    nodes.push(...response.data)

    const pagination = response.pagination
    if (!pagination || pagination.current_page >= pagination.total_pages)
      return nodes
  }
}

/**
 * Lists the enabled nodes registered on this server. It bypasses the node
 * proxy, so it still returns the local list while a remote node is selected.
 */
function getLocalList() {
  return getEveryPage({ enabled: true }, { skipNodeProxy: true })
}

/** Lists every registered node, the disabled ones included. */
function getRegisteredList() {
  return getEveryPage({}, { skipErrHandling: true })
}

const nodeApi = extendCurdApi(useCurdApi<Node>(baseUrl), {
  load_from_settings: () => http.post(`${baseUrl}/load_from_settings`),
  reloadNginx,
  restartNginx,
  syncConfigs,
  getLocalList,
  getRegisteredList,
  getSecret: (id: number) => http.get<{ value: string }>(`${baseUrl}/${id}/secret`),
  rotateCredential: (id: number) => http.post(`${baseUrl}/${id}/credentials/rotate`),
  retryAuthUpgrade: (id: number) => http.post<Node>(`${baseUrl}/${id}/auth-upgrade/retry`),
})

export default nodeApi
