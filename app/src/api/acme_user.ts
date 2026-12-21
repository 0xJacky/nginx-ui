import type { ModelBase } from '@/api/curd'
import { extendCurdApi, http, useCurdApi } from '@uozi-admin/request'

export interface AcmeUser extends ModelBase {
  name: string
  email: string
  ca_dir: string
  registration: { body?: { status: string } }
  /** The server answers a stored value as the redaction sentinel; reveal it with getEab. */
  eab_key_id?: string
  /** The server answers a stored value as the redaction sentinel; reveal it with getEab. */
  eab_hmac_key?: string
}

export interface AcmeUserEab {
  eab_key_id: string
  eab_hmac_key: string
}

const baseUrl = '/acme_users'

const acme_user = extendCurdApi(useCurdApi<AcmeUser>(baseUrl), {
  register: (id: number) => http.post(`${baseUrl}/${id}/register`),
  getEab: (id: number) => http.get<AcmeUserEab>(`${baseUrl}/${id}/eab`),
})

export default acme_user
