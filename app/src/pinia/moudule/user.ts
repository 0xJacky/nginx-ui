import type { CookieChangeOptions } from 'universal-cookie'
import type { TwoFAStatus } from '@/api/2fa'
import type { User } from '@/api/user'
import { useCookies } from '@vueuse/integrations/useCookies'
import twoFA from '@/api/2fa'
import userApi from '@/api/user'
import { isTokenExpired } from '@/lib/auth/tokenExpiry'
import { normalizeLanguageCode } from '@/lib/helper/i18n'
import { summarizeRequestError, useMessageDedupe } from '@/lib/http/error'
import { useSettingsStore } from './settings'

// Matches the release-build two-factor session window on the backend.
const defaultSecureSessionTTL = 60 * 10

export const useUserStore = defineStore('user', () => {
  const cookies = useCookies(['nginx-ui'])

  function getCookieOptions(maxAge: number) {
    return {
      path: '/',
      maxAge,
      sameSite: 'lax' as const,
      secure: window.location.protocol === 'https:',
    }
  }

  const token = ref('')
  const shortToken = ref('')

  // Session restore applies the user language from the persisted profile once,
  // so a reload follows the database choice without reopening the login form.
  // An interactive login settles its own preference and then marks this done.
  let languageRestored = false

  let shortTokenRequest: Promise<void> | null = null
  const shortTokenFailure = useMessageDedupe(30_000)
  let shortTokenRenewedAt = 0

  watch(token, v => {
    if (v) {
      if (!shortToken.value) {
        void fetchShortToken()
      }
    }
    else {
      shortToken.value = ''
    }
  })

  const secureSessionId = ref('')
  // Seconds the backend keeps a verified two-factor session. Reported when the
  // session is created so the cookie does not expire before the server side.
  const secureSessionTTL = ref(defaultSecureSessionTTL)

  function getEmptyTwoFAStatus(): TwoFAStatus {
    return {
      enabled: false,
      otp_status: false,
      passkey_status: false,
      recovery_codes_generated: false,
      recovery_codes_viewed: false,
      recovery_codes_migration_required: false,
    }
  }

  const twoFAStatus = ref<TwoFAStatus>(getEmptyTwoFAStatus())

  // Set while mirroring a cookie another tab wrote, so this tab does not write
  // the shared cookie back with its own, possibly shorter, TTL.
  let syncingFromCookie = false

  watch([secureSessionId, secureSessionTTL], ([id, ttl]) => {
    if (syncingFromCookie) {
      syncingFromCookie = false
      return
    }
    if (id)
      cookies.set('secure_session_id', id, getCookieOptions(ttl || defaultSecureSessionTTL))
    else
      cookies.remove('secure_session_id', { path: '/' })
  })

  function setSecureSession(id: string, ttl?: number) {
    secureSessionTTL.value = ttl && ttl > 0
      ? ttl
      : defaultSecureSessionTTL
    secureSessionId.value = id
  }

  function handleCookieChange({ name, value }: CookieChangeOptions) {
    if (name !== 'secure_session_id')
      return
    const next = value || ''
    if (next === secureSessionId.value)
      return
    syncingFromCookie = true
    secureSessionId.value = next
  }

  // Remove the legacy ambient JWT cookie. Authentication state is persisted by
  // Pinia and sent explicitly through the Authorization header.
  cookies.remove('token', { path: '/' })
  cookies.addChangeListener(handleCookieChange)

  const passkeyRawId = ref('')
  const info = ref<User>({} as User)

  const unreadCount = ref(0)
  const isLogin = computed(() => !!token.value)
  // An unknown role is not read-only here: a profile stored before roles existed
  // has none until it is fetched again, and the server decides anyway.
  const isReadOnly = computed(() => !!info.value.role && info.value.role !== 'admin')
  const passkeyLoginAvailable = computed(() => !!passkeyRawId.value)

  function passkeyLogin(rawId: string, tokenValue: string) {
    passkeyRawId.value = rawId
    login(tokenValue)
  }

  function login(tokenValue: string) {
    token.value = tokenValue
  }

  function logout() {
    languageRestored = false
    token.value = ''
    shortToken.value = ''
    passkeyRawId.value = ''
    secureSessionId.value = ''
    secureSessionTTL.value = defaultSecureSessionTTL
    unreadCount.value = 0
    info.value = {} as User
    twoFAStatus.value = getEmptyTwoFAStatus()
    shortTokenRequest = null
  }

  function expireSession(): boolean {
    if (!isTokenExpired(token.value))
      return false
    logout()
    return true
  }

  /** With onlyRefusals, a server that cannot be reached is not reported. */
  async function fetchShortToken(onlyRefusals = false) {
    if (expireSession() || !token.value)
      return
    if (shortTokenRequest)
      return shortTokenRequest
    const requestedToken = token.value
    const request = userApi.fetchShortToken()
      .then(data => {
        // A response from a previous login must not repopulate the new session.
        if (token.value === requestedToken)
          shortToken.value = data.short_token
      })
      .catch(error => {
        // Never log the Axios error itself: its config carries the
        // Authorization header. Status, code and message are enough.
        console.error('Failed to fetch short token:', summarizeRequestError(error))
        if (token.value === requestedToken && (!onlyRefusals || summarizeRequestError(error).status === 403)) {
          shortTokenFailure.error($gettext('Failed to authorize live connections. Live updates, terminal and log streaming are unavailable until this succeeds. It is retried on the next page or reconnect; reload the page to retry now.'))
        }
      })
      .finally(() => {
        if (shortTokenRequest === request)
          shortTokenRequest = null
      })
    shortTokenRequest = request
    return request
  }

  /**
   * Resolves with the short WebSocket token, requesting one first when there
   * is none. Resolves with an empty string when that fails; the failure has
   * then been reported to the user.
   */
  async function ensureShortToken(): Promise<string> {
    if (!shortToken.value)
      await fetchShortToken()
    return shortToken.value
  }

  /** Resolves with a short token for one WebSocket, see openSecureWebSocket. */
  async function fetchSecureShortToken(sessionId: string): Promise<string> {
    return (await userApi.fetchSecureShortToken(sessionId)).short_token
  }

  /**
   * Requests another short token after a handshake with `rejected` failed. The
   * token may no longer be valid, for example after an update or when the
   * cookies of the browser were cleared, and every reconnect would fail the
   * same way. The reason is not visible to a WebSocket client, so this also
   * runs while the server is down, at most twice a minute. The current token
   * stays until there is another one.
   */
  async function renewShortToken(rejected: string) {
    if (!rejected || shortToken.value !== rejected || Date.now() - shortTokenRenewedAt < 30_000)
      return
    shortTokenRenewedAt = Date.now()
    await fetchShortToken(true)
  }

  /**
   * Applies the language the user profile carries, once per restored session.
   * An interactive login calls getCurrentUser with applyRestoredLanguage set
   * to false, so the language picked before login keeps precedence, and marks
   * the restore settled afterward.
   */
  function restoreLanguage(language?: string) {
    if (languageRestored)
      return
    const normalized = normalizeLanguageCode(language ?? info.value?.language)
    if (!normalized)
      return
    languageRestored = true
    const settings = useSettingsStore()
    if (settings.language !== normalized)
      settings.set_language(normalized)
  }

  function markLanguageRestored() {
    languageRestored = true
  }

  async function getCurrentUser(options: { applyRestoredLanguage?: boolean } = {}) {
    try {
      const data = await userApi.getCurrentUser()
      info.value = {
        ...data,
        language: normalizeLanguageCode(data.language) || data.language,
      }
      if (options.applyRestoredLanguage !== false)
        restoreLanguage()
      return data
    }
    catch (error) {
      console.error('Failed to get current user:', summarizeRequestError(error))
      throw error
    }
  }

  async function refreshTwoFAStatus() {
    if (!token.value)
      return twoFAStatus.value

    try {
      const status = await twoFA.status()
      twoFAStatus.value = status
      return status
    }
    catch (error) {
      console.error('Failed to refresh 2FA status:', summarizeRequestError(error))
      return twoFAStatus.value
    }
  }

  async function updateCurrentUser(userData: Partial<User>) {
    try {
      const response = await userApi.updateCurrentUser(userData as User)
      info.value = {
        ...info.value,
        ...userData,
      }
      return response.data
    }
    catch (error) {
      console.error('Failed to update current user:', summarizeRequestError(error))
      throw error
    }
  }

  async function updateCurrentUserPassword(data: { old_password: string, new_password: string }) {
    try {
      const response = await userApi.updateCurrentUserPassword(data)
      return response.data
    }
    catch (error) {
      console.error('Failed to update password:', summarizeRequestError(error))
      throw error
    }
  }

  async function updateCurrentUserLanguage(language: string) {
    const normalized = normalizeLanguageCode(language)
    if (!normalized)
      return
    try {
      await userApi.updateCurrentUserLanguage({ language: normalized })
      info.value.language = normalized
      // A language chosen while logged in is the new preference; do not let a
      // later profile refresh overwrite it with an older database value.
      languageRestored = true
    }
    catch (error) {
      console.error('Failed to update language:', summarizeRequestError(error))
      throw error
    }
  }

  // On store initialization, if token exists, fetch a fresh short token
  if (token.value) {
    fetchShortToken()
  }

  return {
    token,
    shortToken,
    unreadCount,
    secureSessionId,
    secureSessionTTL,
    setSecureSession,
    passkeyRawId,
    info,
    twoFAStatus,
    isLogin,
    isReadOnly,
    passkeyLoginAvailable,
    passkeyLogin,
    login,
    logout,
    restoreLanguage,
    markLanguageRestored,
    expireSession,
    fetchShortToken,
    ensureShortToken,
    renewShortToken,
    fetchSecureShortToken,
    refreshTwoFAStatus,
    getCurrentUser,
    updateCurrentUser,
    updateCurrentUserPassword,
    updateCurrentUserLanguage,
  }
}, {
  persist: {
    pick: [
      'token',
      'secureSessionId',
      'secureSessionTTL',
      'passkeyRawId',
      'info',
      'unreadCount',
    ],
  },
})
