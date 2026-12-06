import type { AutoCertChallengeMethod } from './auto_cert'
import type { AcmeUser } from '@/api/acme_user'
import type { CertAdvisoryFinding } from '@/api/cert_advisory'
import type { ModelBase } from '@/api/curd'
import type { DnsCredential } from '@/api/dns_credential'
import type { ConfigStatus, PrivateKeyType } from '@/constants'
import { extendCurdApi, http, useCurdApi } from '@uozi-admin/request'
import { normalizePrivateKeyType, PrivateKeyTypeEnum } from '@/constants'

export const CertStatus = {
  Pending: 'pending',
  Success: 'success',
  Failure: 'failure',
} as const

export type CertStatusType = '' | typeof CertStatus[keyof typeof CertStatus]

/** Summary state computed by the backend for the list and the editor. */
export type CertState = 'valid' | 'expiring' | 'expired' | 'failed' | 'issuing' | 'not_issued' | 'manual'

/** How the certificate gets its next version. */
export type CertRenewalMethod = 'dns01' | 'http01' | 'upload' | 'self_signed' | 'sync'

/** Segments of the certificate list. `advisory` lists the certificates that need action. */
export type CertListFilter = 'all' | 'expiring' | 'failed' | 'expired' | 'advisory'

export interface CertListCounts extends Record<Exclude<CertListFilter, 'advisory'>, number> {
  /** Certificates with at least one advisory no ignore covers. */
  needs_action: number
}

export interface SelfSignedCertConfig {
  ip_addresses: string[]
  validity_days: number
}

export interface Cert extends ModelBase {
  name: string
  domains: string[]
  filename: string
  ssl_certificate_path: string
  ssl_certificate: string
  ssl_certificate_key_path: string
  ssl_certificate_key: string
  auto_cert: number
  challenge_method: keyof typeof AutoCertChallengeMethod
  profile: string
  dns_credential_id: number
  dns_credential?: DnsCredential
  acme_user_id: number
  acme_user?: AcmeUser
  key_type: string
  log: string
  certificate_info: CertificateInfo
  deployment_status: CertificateDeploymentStatus
  used_by?: CertificateUsage[]
  sync_node_ids: number[]
  must_staple: boolean
  /** Free-form payload owned by the plugin that implements the challenge method. */
  challenge_config?: Record<string, unknown>
  enable_common_name: boolean
  revoke_old: boolean
  status: CertStatusType
  last_error: string
  last_attempt_at: string | null
  self_signed_config?: SelfSignedCertConfig
  state?: CertState
  /** Whole days until expiry, negative once expired. */
  days_left?: number
  /** When automatic renewal is expected to run. */
  renew_at?: string
  renewal_method?: CertRenewalMethod
  /** Latest issuance or automatic renewal attempt. */
  last_renewal_at?: string
  last_renewal_error?: string
  renewal_failed?: boolean
  /** Provider name of the DNS credential. */
  dns_provider?: string
  /** Node the certificate was issued for by this instance, 0 for none. */
  delegated_node_id?: number
  delegated_node_name?: string
  /** Configuration on that node the certificate was issued for. */
  delegated_config_name?: string
  /** Where the node keeps the certificate files. */
  remote_ssl_certificate_path?: string
  remote_ssl_certificate_key_path?: string
  /** Advisories no ignore covers; only certificates issued through ACME by Nginx UI get any. */
  advisories?: CertAdvisoryFinding[]
}

export interface CertificateDeploymentStatus {
  state: 'not_applicable' | 'consistent' | 'legacy_drift' | 'mismatch' | 'unreadable'
  site_name?: string
  managed_certificate_path?: string
  managed_certificate_key_path?: string
  configured_certificate_paths?: string[]
  configured_certificate_key_paths?: string[]
  automatic_migration_available: boolean
  error?: string
}

/** A site or stream whose configuration loads the certificate. */
export interface CertificateUsage {
  kind: 'site' | 'stream'
  name: string
  status: ConfigStatus
}

export interface ImportExistingCertPayload {
  name?: string
  ssl_certificate_path?: string
  ssl_certificate_key_path?: string
  key_type?: string
}

export interface DiscoveredCertificatePair {
  name?: string
  dir?: string
  ssl_certificate_path: string
  ssl_certificate_key_path: string
  fingerprint: string
  key_type: string
  certificate_info?: CertificateInfo
}

export interface DiscoverNewCertsPayload {
  new_only?: boolean
}

export interface DiscoverNewCertsResponse {
  candidates: DiscoveredCertificatePair[]
}

export interface CertificateInfo {
  subject_name: string
  issuer_name: string
  issuer_organization?: string
  not_after: string
  not_before: string
  subject_alt_names?: string[]
}

export interface CertificateResult {
  ssl_certificate: string
  ssl_certificate_key: string
  key_type: PrivateKeyType
  profile?: string
}

export interface SelfSignedCertPayload {
  name: string
  domains: string[]
  ip_addresses: string[]
  key_type: string
  validity_days: number
  sync_node_ids?: number[]
}

export type CertificateFileFormat = 'crt' | 'key' | 'pfx'

export interface CertificateDownloadPayload {
  format: CertificateFileFormat | 'zip'
  // Files to pack when format is zip
  formats?: CertificateFileFormat[]
  pfx_password?: string
}

export interface CertificateArchive {
  name: string
  ssl_certificate: string
  ssl_certificate_key: string
  certificate_file_name: string
  private_key_file_name: string
  chain_completed_from_zip: boolean
}

// toSelfSignedPayload maps a persisted Cert to an editable self-signed payload.
export function toSelfSignedPayload(c: Cert): SelfSignedCertPayload {
  const domains = c.domains?.length
    ? [...c.domains]
    : ['']
  const ipAddresses = c.self_signed_config?.ip_addresses?.length
    ? [...c.self_signed_config.ip_addresses]
    : ['']
  // Backend stores key_type in its canonical form (EC256, RSA2048…); the
  // form ASelect expects the legacy keys (P256, 2048…). Normalize so the
  // option highlights correctly when editing an existing self-signed cert.
  const keyType = normalizePrivateKeyType(c.key_type) || PrivateKeyTypeEnum.P256
  return {
    name: c.name ?? '',
    domains,
    ip_addresses: ipAddresses,
    key_type: keyType,
    validity_days: c.self_signed_config?.validity_days || 365,
    sync_node_ids: [
      ...(c.sync_node_ids ?? []),
    ],
  }
}

export interface CertListParams {
  page?: number
  page_size?: number
  keyword?: string
  state?: CertListFilter
  with_counts?: boolean
}

export interface CertListResponse {
  data: Cert[]
  pagination: {
    total: number
    per_page: number
    current_page: number
    total_pages: number
  }
  counts?: CertListCounts
}

export interface RecommendCertResponse {
  certificate: Cert | null
}

const cert = extendCurdApi(useCurdApi<Cert>('/certs'), {
  import_existing(payload: ImportExistingCertPayload): Promise<Cert> {
    return http.post('/cert_import', payload)
  },
  discover_new(payload: DiscoverNewCertsPayload): Promise<DiscoverNewCertsResponse> {
    return http.post('/cert_discover_new', payload)
  },
  generate_self_signed(payload: SelfSignedCertPayload): Promise<Cert> {
    return http.post('/self_signed_cert', payload)
  },
  modify_self_signed(id: number, payload: SelfSignedCertPayload): Promise<Cert> {
    return http.post(`/self_signed_cert/${id}`, payload)
  },
  download_file(id: number, payload: CertificateDownloadPayload): Promise<Blob> {
    return http.post(`/certs/${id}/download`, payload, { responseType: 'blob' })
  },
  // Same endpoint as getList, with the state filter and the per filter counts.
  get_overview_list(params: CertListParams): Promise<CertListResponse> {
    return http.get('/certs', { params })
  },
  /** Deletes a certificate; a delegated one also removes its files on the node when asked. */
  remove(id: number, removeRemote = false): Promise<void> {
    return http.delete(`/certs/${id}`, {
      params: removeRemote
        ? { remove_remote: true }
        : undefined,
    })
  },
  set_auto_renewal(id: number, enabled: boolean): Promise<Cert> {
    return http.post(`/certs/${id}/auto_renewal`, { enabled })
  },
  // Picks the certificate that covers every domain best; null when none does.
  recommend(domains: string[]): Promise<RecommendCertResponse> {
    return http.post('/cert_recommendation', { domains })
  },
  parse_archive(file: File): Promise<CertificateArchive> {
    const formData = new FormData()
    formData.append('file', file)
    return http.post('/cert_parse_archive', formData, {
      headers: { 'Content-Type': 'multipart/form-data' },
    })
  },
})

export default cert
