import type { ModelBase, Pagination } from '@/api/curd'
import type { DnsCredential } from '@/api/dns_credential'
import { http, useCurdApi } from '@uozi-admin/request'

export interface DNSDomain extends ModelBase {
  domain: string
  description?: string
  dns_credential_id: number
  dns_credential?: {
    id: number
    name: string
    provider: string
    provider_code?: string
  }
}

export interface DNSRecord {
  id: string
  type: string
  name: string
  content: string
  ttl: number
  line?: string
  priority?: number
  weight?: number
  proxied?: boolean
  comment?: string
}

export interface DNSRecordLine {
  code: string
  name?: string
  display_name?: string
  father_code?: string
}

export interface DDNSRecordTarget {
  id: string
  name: string
  type: string
}

export type DDNSIPVersion
  = | 'ipv4'
    | 'ipv6'
    | 'ipv4_ipv6'
    | 'ipv6_ipv4'

export interface DDNSConfig {
  enabled: boolean
  interval_seconds: number
  ip_version: DDNSIPVersion
  cleanup_conflicting_records: boolean
  targets: DDNSRecordTarget[]
  deleted_records?: DDNSRecordTarget[]
  last_ipv4?: string
  last_ipv6?: string
  last_run_at?: string
  last_error?: string
}

export interface DDNSDomainItem {
  id: number
  domain: string
  credential_name?: string
  credential_provider?: string
  config: DDNSConfig
}

export interface UpdateDDNSPayload {
  enabled: boolean
  interval_seconds: number
  ip_version: DDNSIPVersion
  cleanup_conflicting_records: boolean
  record_ids: string[]
}

export interface DomainListParams {
  keyword?: string
  credential_id?: number
  page?: number
  per_page?: number
}

export interface RecordListParams {
  type?: string
  name?: string
  page?: number
  per_page?: number
}

export interface RecordPayload {
  type: string
  name: string
  content: string
  ttl: number
  line?: string
  priority?: number
  weight?: number
  proxied?: boolean
  comment?: string
}

const baseDomainUrl = '/dns/domains'

const domainApi = useCurdApi<DNSDomain>(baseDomainUrl)

export const dnsApi = {
  ...domainApi,
  listRecords(domainId: number, params?: RecordListParams) {
    return http.get<{ data: DNSRecord[], pagination: Pagination }>(`${baseDomainUrl}/${domainId}/records`, { params })
  },
  /** Lists the records on every page, not only the first one. */
  async listAllRecords(domainId: number, filters?: Pick<RecordListParams, 'name' | 'type'>) {
    const firstPage = await dnsApi.listRecords(domainId, { ...filters, page: 1, per_page: 200 })
    const { total } = firstPage.pagination
    if (total <= firstPage.data.length)
      return firstPage
    return dnsApi.listRecords(domainId, { ...filters, page: 1, per_page: total })
  },
  listRecordLines(domainId: number) {
    return http.get<{ data: DNSRecordLine[] }>(`${baseDomainUrl}/${domainId}/record-lines`)
  },
  createRecord(domainId: number, payload: RecordPayload) {
    return http.post<DNSRecord>(`${baseDomainUrl}/${domainId}/records`, payload)
  },
  updateRecord(domainId: number, recordId: string, payload: RecordPayload) {
    return http.put<DNSRecord>(`${baseDomainUrl}/${domainId}/records/${encodeURIComponent(recordId)}`, payload)
  },
  deleteRecord(domainId: number, recordId: string) {
    return http.delete(`${baseDomainUrl}/${domainId}/records/${encodeURIComponent(recordId)}`)
  },
  getDDNSConfig(domainId: number) {
    return http.get<DDNSConfig>(`${baseDomainUrl}/${domainId}/ddns`)
  },
  updateDDNSConfig(domainId: number, payload: UpdateDDNSPayload) {
    return http.put<DDNSConfig>(`${baseDomainUrl}/${domainId}/ddns`, payload)
  },
  listDDNS() {
    return http.get<{ data: DDNSDomainItem[] }>(`/dns/ddns`)
  },
  deleteDDNSConfig(domainId: number) {
    return http.delete(`${baseDomainUrl}/${domainId}/ddns`)
  },
}

export type { DnsCredential }
