import { beforeEach, describe, expect, mock, test } from 'bun:test'
import { createPinia, defineStore, setActivePinia } from 'pinia'
import { computed, nextTick, ref, watch } from 'vue'

const reportedErrors: string[] = []
Object.assign(globalThis, {
  defineStore,
  computed,
  ref,
  watch,
  // The user store now reaches the settings store, whose persisted options
  // name localStorage while the module loads.
  localStorage: {
    getItem: () => null,
    setItem: () => {},
    removeItem: () => {},
  },
  window: Object.assign(new EventTarget(), {
    location: { protocol: 'http:' },
  }),
  $gettext: (text: string) => text,
})
// The HTTP error handler reports through antdv-next's static message holder,
// which the user store shares with curd.
mock.module('antdv-next', () => ({
  message: {
    error: (content: string) => reportedErrors.push(content),
  },
  notification: {
    // The live-auth banner is longer than the toast limit, so it now arrives
    // through the closable notification holder.
    error: (args: { description: string }) => reportedErrors.push(args.description),
  },
}))
mock.module('@vueuse/integrations/useCookies', () => ({
  useCookies: () => ({
    set() {},
    remove() {},
    addChangeListener() {},
  }),
}))
mock.module('../src/api/2fa', () => ({ default: {} }))
const requests: ((data: { short_token: string }) => void)[] = []
let failShortTokenRequests = false
mock.module('../src/api/user', () => ({
  default: {
    fetchShortToken: () => failShortTokenRequests
      ? Promise.reject(new Error('Session binding cookie required'))
      : new Promise(resolve => requests.push(resolve)),
  },
}))
const { useUserStore } = await import('../src/pinia/moudule/user')
const { useSettingsStore } = await import('../src/pinia/moudule/settings')
const { default: gettext } = await import('../src/gettext')

function token(exp: number) {
  return `header.${btoa(JSON.stringify({ exp }))}.signature`
}

beforeEach(() => {
  setActivePinia(createPinia())
  requests.length = 0
  reportedErrors.length = 0
  failShortTokenRequests = false
})

describe('user session lifecycle', () => {
  test('expiry clears all user credentials and avoids fetching a short token', async () => {
    const user = useUserStore()
    user.shortToken = 'old-short-token'
    user.secureSessionId = 'old-secure-session'
    user.passkeyRawId = 'old-passkey'
    user.login(token(1))
    expect(user.expireSession()).toBe(true)
    await nextTick()
    expect(user.token).toBe('')
    expect(user.shortToken).toBe('')
    expect(user.secureSessionId).toBe('')
    expect(user.passkeyRawId).toBe('')
    expect(user.isLogin).toBe(false)
    expect(requests).toHaveLength(0)
  })

  test('late short-token responses cannot restore logged-out state', async () => {
    const user = useUserStore()
    user.login(token(Date.now() / 1000 + 3600))
    const pending = user.fetchShortToken()
    user.logout()
    requests[0]({ short_token: 'stale' })
    await pending
    expect(user.shortToken).toBe('')
  })

  test('a new login gets its own short token while the old request is still pending', async () => {
    const user = useUserStore()
    user.login(token(Date.now() / 1000 + 3600))
    const oldRequest = user.fetchShortToken()
    user.logout()
    user.login(token(Date.now() / 1000 + 7200))
    const newRequest = user.fetchShortToken()
    expect(requests).toHaveLength(2)
    requests[0]({ short_token: 'old' })
    await oldRequest
    expect(user.shortToken).toBe('')
    const deduplicated = user.fetchShortToken()
    expect(requests).toHaveLength(2)
    requests[1]({ short_token: 'new' })
    await Promise.all([newRequest, deduplicated])
    expect(user.shortToken).toBe('new')
  })

  test('ensureShortToken reuses the current short token', async () => {
    const user = useUserStore()
    user.login(token(Date.now() / 1000 + 3600))
    await nextTick()
    requests.length = 0
    user.shortToken = 'abcdefghijklmnop'
    expect(await user.ensureShortToken()).toBe('abcdefghijklmnop')
    expect(requests).toHaveLength(0)
  })

  test('ensureShortToken requests a missing short token once for concurrent callers', async () => {
    const user = useUserStore()
    user.login(token(Date.now() / 1000 + 3600))
    const first = user.ensureShortToken()
    const second = user.ensureShortToken()
    expect(requests).toHaveLength(1)
    requests[0]({ short_token: 'abcdefghijklmnop' })
    expect(await Promise.all([first, second])).toEqual(['abcdefghijklmnop', 'abcdefghijklmnop'])
  })

  test('a failed short-token request keeps the session and is reported', async () => {
    failShortTokenRequests = true
    const user = useUserStore()
    user.login(token(Date.now() / 1000 + 3600))
    expect(await user.ensureShortToken()).toBe('')
    expect(user.isLogin).toBe(true)
    expect(reportedErrors).toHaveLength(1)
    expect(reportedErrors[0]).toContain('Failed to authorize live connections')
  })

  test('a rejected short token is replaced, and kept while there is no other', async () => {
    const user = useUserStore()
    user.login(token(Date.now() / 1000 + 3600))
    const issued = user.ensureShortToken()
    requests[0]({ short_token: 'rejected' })
    await issued
    requests.length = 0

    // A token that is not the current one says nothing about the current one.
    await user.renewShortToken('older')
    await user.renewShortToken('')
    expect(requests).toHaveLength(0)

    const renewed = user.renewShortToken('rejected')
    // Several sockets fail together, and their reconnects keep failing.
    void user.renewShortToken('rejected')
    expect(requests).toHaveLength(1)
    expect(user.shortToken).toBe('rejected')
    requests[0]({ short_token: 'renewed' })
    await renewed
    expect(user.shortToken).toBe('renewed')
    expect(reportedErrors).toHaveLength(0)
  })

  test('only a refusal is reported when a short token is renewed', async () => {
    const user = useUserStore()
    user.login(token(Date.now() / 1000 + 3600))
    const issued = user.ensureShortToken()
    requests[0]({ short_token: 'rejected' })
    await issued
    failShortTokenRequests = true
    await user.renewShortToken('rejected')
    expect(user.shortToken).toBe('rejected')
    expect(reportedErrors).toHaveLength(0)
  })

  test('session restore applies the profile language once in canonical form', () => {
    const user = useUserStore()
    const settings = useSettingsStore()
    user.login(token(Date.now() / 1000 + 3600))
    user.info = { language: 'zh-CN' } as typeof user.info

    user.restoreLanguage()

    expect(gettext.current).toBe('zh_CN')
    expect(settings.language).toBe('zh_CN')

    settings.set_language('en')
    user.restoreLanguage()
    expect(gettext.current).toBe('en')

    user.logout()
    user.restoreLanguage('zh-Hant')
    expect(gettext.current).toBe('zh_TW')
  })
})
