import type { CosyError } from '@/lib/http/types'
import { http } from '@uozi-admin/request'

export type NpmImportWarning = 'https' | 'block_exploits' | 'caching' | 'advanced' | 'access_missing'

export interface NpmImportItem {
  id: string
  kind: 'site' | 'stream'
  name: string
  source: 'proxy_host' | 'redirection_host' | 'dead_host' | 'stream'
  domains: string[]
  target: string
  /** The state in Nginx Proxy Manager; imported configurations start disabled. */
  enabled: boolean
  content: string
  warnings: NpmImportWarning[]
  problem?: 'invalid' | 'exists'
}

export interface NpmImportResult {
  id: string
  kind: NpmImportItem['kind']
  name: string
  error?: CosyError
}

function post<T>(url: string, file: File, ids?: string[]) {
  const form = new FormData()
  form.append('file', file)
  if (ids)
    form.append('ids', ids.join(','))
  return http.post<{ data: T[] }>(url, form, {
    headers: { 'Content-Type': 'multipart/form-data;charset=UTF-8' },
  })
}

const npmImport = {
  preview: (file: File) => post<NpmImportItem>('/sites/import/npm/preview', file),
  run: (file: File, ids: string[]) => post<NpmImportResult>('/sites/import/npm', file, ids),
}

export default npmImport
