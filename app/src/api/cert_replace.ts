import type { ConfigStatus } from '@/constants'
import { http } from '@uozi-admin/request'

export type ReplacePairState = 'ready' | 'current' | 'blocked'

/** Why a certificate, or every certificate of a file, cannot be replaced. */
export type ReplaceReason
  = | 'include'
    | 'variable'
    | 'not_a_file'
    | 'missing_key'
    | 'outside_server'
    | 'key_algorithm'
    | 'unknown_key'
    | 'maintenance'
    | 'ingress'
    | 'enabled_copy'
    | 'unreadable'

export interface ReplaceCertificate {
  id: number
  name: string
  ssl_certificate: string
  ssl_certificate_key: string
  key_algorithm: string
  not_after: string
}

/** A certificate a site or stream loads now, with its key. */
export interface ReplacePair {
  /** Identifies the pair within its file for one revision. */
  id: number
  /** Number of the server block in the file, -1 outside of them. */
  server: number
  server_names: string[]
  certificate: string
  certificate_key: string
  certificate_id?: number
  certificate_name?: string
  key_algorithm?: string
  not_after?: string
  state: ReplacePairState
  reason?: ReplaceReason
  /** Server names the new certificate is not valid for. */
  uncovered_names?: string[]
  /** Server names that cannot be compared with the certificate. */
  unchecked_names?: string[]
}

export interface ReplaceTarget {
  kind: 'site' | 'stream'
  name: string
  status: ConfigStatus
  reason?: ReplaceReason
  remote_deploy: boolean
  /** The Nginx of this node loads the file, whatever the status says. */
  loaded: boolean
  sync_nodes: number
  pairs: ReplacePair[]
  revision: string
}

export interface ReplacePreview {
  certificate: ReplaceCertificate
  targets: ReplaceTarget[]
}

export interface ReplaceRequest {
  targets: (Pick<ReplaceTarget, 'kind' | 'name' | 'revision'> & { pairs: number[] })[]
  accept_uncovered_names: boolean
}

export interface ReplaceResult {
  targets: {
    kind: 'site' | 'stream'
    name: string
    pairs: number
    apply_state: string
    sync_nodes: number
  }[]
}

const certReplace = {
  preview(id: number): Promise<ReplacePreview> {
    return http.get(`/certs/${id}/replace_targets`)
  },
  // The dialog shows the failure itself: the output of nginx -t is too long
  // for a toast.
  apply(id: number, payload: ReplaceRequest): Promise<ReplaceResult> {
    return http.post(`/certs/${id}/replace`, payload, { skipErrHandling: true })
  },
}

export default certReplace
