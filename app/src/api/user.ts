import type { ModelBase } from '@/api/curd'
import { extendCurdApi, http, useCurdApi } from '@uozi-admin/request'

export interface User extends ModelBase {
  name: string
  password: string
  enabled_2fa: boolean
  mfa_required: boolean
  mfa_policy_source: 'optional' | 'user' | 'global'
  mfa_pending: boolean
  status: boolean
  language: string
  role: UserRole
  /** "oidc" when the groups at the provider set the role at every login. */
  role_source: 'local' | 'oidc'
}

export type UserRole = 'admin' | 'read_only'

const user = extendCurdApi(useCurdApi<User>('/users'), {
  resetMFA: (id: number) => http.post(`/users/${id}/mfa/reset`),
  getCurrentUser: () => {
    return http.get('/user', { skipNodeProxy: true })
  },
  updateCurrentUser: (data: Partial<User>) => {
    return http.post('/user', data, { skipNodeProxy: true })
  },
  updateCurrentUserPassword: (data: { old_password: string, new_password: string }) => {
    return http.post('/user/password', data, { skipNodeProxy: true })
  },
  updateCurrentUserLanguage: (data: { language: string }) => {
    return http.post('/user/language', data, { skipNodeProxy: true })
  },
  // The caller reports a failure itself. The endpoint also answers 403 when
  // the session-binding cookie is missing, which must not end the session.
  fetchShortToken: (): Promise<{ short_token: string }> => {
    return http.post('/token/short', {}, { skipNodeProxy: true, skipAuthRedirect: true, skipErrHandling: true })
  },
  // A short token for one WebSocket. With a session id it also stands for that
  // verified two-factor session and is valid for a minute.
  fetchSecureShortToken: (secureSessionId: string): Promise<{ short_token: string }> => {
    return http.post('/token/short', { secure_session: !!secureSessionId }, {
      skipNodeProxy: true,
      skipAuthRedirect: true,
      headers: secureSessionId
        ? { 'X-Secure-Session-ID': secureSessionId }
        : {},
    })
  },
})

export default user
