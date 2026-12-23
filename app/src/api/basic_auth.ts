import type { ModelBase } from '@/api/curd'
import type { NgxConfig } from '@/api/ngx'
import { extendCurdApi, http, useCurdApi } from '@uozi-admin/request'

export type BasicAuthHashFormat = 'auto' | 'sha512' | 'apr1'

export interface BasicAuthReference {
  // Configuration file relative to the Nginx configuration directory.
  file: string
  // Name of the site, empty for any other configuration file.
  site: string
  server: number
  server_name: string
  location?: string
  slug: string
}

export interface BasicAuthFile extends ModelBase {
  name: string
  slug: string
  hash_format: BasicAuthHashFormat
  path: string
  // User names only; the server never returns password hashes.
  users: string[]
  // The file is gone from the disk, so Nginx answers 403.
  missing: boolean
  references: BasicAuthReference[]
}

// A server is open or asks for a password; locations inherit the server, are
// open, use their own file or are kept open for ACME challenges. Manual
// blocks contain auth_basic directives Nginx UI does not manage.
export type BasicAuthMode = 'off' | 'inherit' | 'file' | 'acme' | 'manual'

export interface BasicAuthLocationState {
  index: number
  path: string
  mode: BasicAuthMode
  slug?: string
}

export interface BasicAuthServerState {
  index: number
  server_name: string
  mode: BasicAuthMode
  slug?: string
  locations: BasicAuthLocationState[]
}

export interface BasicAuthChange {
  server: number
  location?: number
  mode: 'off' | 'inherit' | 'file'
  slug?: string
}

export interface BasicAuthSource {
  content?: string
  config?: NgxConfig
}

export interface BasicAuthResult extends BasicAuthSource {
  servers: BasicAuthServerState[]
}

const baseUrl = '/basic_auth_files'

function userUrl(id: number, username: string) {
  return `${baseUrl}/${id}/users/${encodeURIComponent(username)}`
}

const basicAuth = extendCurdApi(useCurdApi<BasicAuthFile>(baseUrl), {
  getAll: (): Promise<{ data: BasicAuthFile[] }> => http.get(baseUrl),
  addUser: (id: number, username: string, password: string): Promise<BasicAuthFile> =>
    http.post(`${baseUrl}/${id}/users`, { username, password }),
  setPassword: (id: number, username: string, password: string): Promise<BasicAuthFile> =>
    http.put(userUrl(id, username), { password }),
  deleteUser: (id: number, username: string): Promise<BasicAuthFile> =>
    http.delete(userUrl(id, username)),
  // The editor refreshes the state while the operator types, so an
  // unparsable intermediate state must not raise an error toast.
  getState: (source: BasicAuthSource): Promise<BasicAuthResult> =>
    http.post('/basic_auth/state', source, { skipErrHandling: true }),
  apply: (source: BasicAuthSource, changes: BasicAuthChange[]): Promise<BasicAuthResult> =>
    http.post('/basic_auth/apply', { ...source, changes }),
})

export default basicAuth
