<script setup lang="ts">
import type { FormInstance } from 'antdv-next'
import type { AuthResponse } from '@/api/auth'
import { KeyOutlined, LoadingOutlined, LockOutlined, UserOutlined } from '@antdv-next/icons'
import { startAuthentication } from '@simplewebauthn/browser'
import auth from '@/api/auth'
import install from '@/api/install'
import passkey from '@/api/passkey'
import loadTranslations from '@/api/translations'
import { DevDebugPanel } from '@/components/DevDebugPanel'
import ICP from '@/components/ICP'
import SetLanguage from '@/components/SetLanguage'
import SwitchAppearance from '@/components/SwitchAppearance'
import Authorization from '@/components/TwoFA'
import MFALogin from '@/components/TwoFA/MFALogin.vue'
import PasskeyRecovery from '@/components/TwoFA/PasskeyRecovery.vue'
import gettext from '@/gettext'
import { loadDayjsLocale } from '@/lib/helper/dayjsLocale'
import { normalizeLanguageCode } from '@/lib/helper/i18n'
import { useSettingsStore, useUserStore } from '@/pinia'

const thisYear = new Date().getFullYear()

const route = useRoute()
const router = useRouter()

const loading = ref(false)
const { message } = useGlobalApp()
const enabled2FA = ref(false)
const mfaPreAuthId = ref('')
// Offers a recovery code after the passkey of an account without an
// authenticator app could not be used.
const canRecoverPasskey = ref(false)

// Debug data for development
const debugData = computed(() => ({
  loading: loading.value,
  enabled2FA: enabled2FA.value,
  routeQuery: route.query,
  currentYear: thisYear,
}))

const loadingIndicator = h(LoadingOutlined, {
  style: {
    fontSize: '32px',
    color: '#1890ff',
  },
  spin: true,
})

function simulateLoading() {
  loading.value = true
  setTimeout(() => {
    loading.value = false
  }, 3000)
}

function simulate2FA() {
  enabled2FA.value = !enabled2FA.value
}

function toggleDebugLoading() {
  loading.value = !loading.value
}

install.get_lock().then(async (r: { lock: boolean }) => {
  if (!r.lock)
    await router.push('/install')
})
const refOTP = useTemplateRef('refOTP')
const passcode = ref('')
const recoveryCode = ref('')
const passkeyConfigStatus = ref(false)

const modelRef = reactive({
  username: '',
  password: '',
})

const rulesRef = reactive({
  username: [
    {
      required: true,
      message: () => $gettext('Please input your username!'),
    },
  ],
  password: [
    {
      required: true,
      message: () => $gettext('Please input your password!'),
    },
  ],
})

const formRef = ref<FormInstance>()
const userStore = useUserStore()
const settingsStore = useSettingsStore()
const { login, passkeyLogin } = userStore
const { setSecureSession } = userStore

interface LoginSuccessOptions {
  token?: string
  secureSessionId?: string
  secureSessionTTL?: number
  loginType?: 'normal' | 'passkey'
  passkeyRawId?: string
  showSuccessMessage?: boolean
}

async function handleLoginSuccess(options: LoginSuccessOptions = {}) {
  const {
    token,
    secureSessionId: sessionId,
    loginType = 'normal',
    passkeyRawId,
    showSuccessMessage = true,
  } = options

  if (showSuccessMessage) {
    message.success($gettext('Login successful'), 1)
  }

  if (loginType === 'passkey' && passkeyRawId && token) {
    passkeyLogin(passkeyRawId, token)
  }
  else if (token) {
    login(token)
  }

  await nextTick()

  if (sessionId) {
    setSecureSession(sessionId, options.secureSessionTTL)
  }

  await userStore.fetchShortToken()
  // The language picked before login keeps precedence; this is an interactive
  // login, not a session restore, so the profile must not overwrite it first.
  await userStore.getCurrentUser({ applyRestoredLanguage: false })
  await nextTick()
  const currentLanguage = normalizeLanguageCode(gettext.current) || 'en'
  const userLanguage = normalizeLanguageCode(userStore.info?.language)
  if (currentLanguage !== 'en' && currentLanguage !== userLanguage) {
    await userStore.updateCurrentUserLanguage(currentLanguage)
  }
  else {
    if (userLanguage)
      await settingsStore.set_language(userLanguage)
    // The interactive choice now wins; a later profile refresh must not apply
    // a stale database language over it.
    userStore.markLanguageRestored()
  }
  // App.vue loaded the catalog for the pre-login language only; adopting the
  // profile language needs its own catalog and dayjs locale now.
  await Promise.all([
    loadTranslations(route),
    loadDayjsLocale(gettext.current),
  ])

  if (window.location.search) {
    const newUrl = window.location.pathname + window.location.hash
    window.history.replaceState(null, '', newUrl)
  }

  const next = (route.query?.next || '').toString()
  await router.push(next && next !== '/'
    ? next
    : '/dashboard/server')
}

function beginMFA(id: string) {
  mfaPreAuthId.value = id
  modelRef.password = ''
  const next = route.query.next?.toString()
  const params = next
    ? `?next=${encodeURIComponent(next)}`
    : ''
  window.history.replaceState(null, '', `${window.location.pathname}#/login${params}`)
}

async function completeMFA(response: AuthResponse) {
  await handleLoginSuccess({ token: response.token, secureSessionId: response.secure_session_id, secureSessionTTL: response.secure_session_ttl })
}

async function handleSSOResponse(response: AuthResponse) {
  if (response.code === 197 && response.pre_auth_id)
    beginMFA(response.pre_auth_id)
  else if (response.token)
    await completeMFA(response)
}

async function onSubmit() {
  if (loading.value)
    return

  modelRef.username = modelRef.username.trim()
  modelRef.password = modelRef.password.trim()

  // The later steps replace the form; its values were validated before.
  if (!enabled2FA.value && !canRecoverPasskey.value) {
    if (!formRef.value)
      return
    try {
      await formRef.value.validate()
    }
    catch {
      return
    }
  }

  if (loading.value)
    return

  try {
    loading.value = true

    await auth.login(modelRef.username, modelRef.password, passcode.value, recoveryCode.value).then(async r => {
      switch (r.code) {
        case 200:
          await handleLoginSuccess({
            token: r.token,
            secureSessionId: r.secure_session_id,
            secureSessionTTL: r.secure_session_ttl,
          })
          break
        case 197:
          if (r.pre_auth_id)
            beginMFA(r.pre_auth_id)
          break
        case 199:
          enabled2FA.value = true
          break
        case 198: {
          if (!r.pre_auth_id || !r.options?.publicKey)
            throw new Error('Passkey pre-authentication response is incomplete')

          // Shown when the passkey fails below; a login that succeeds leaves the page.
          canRecoverPasskey.value = !!r.recovery_codes_generated
          const assertion = await startAuthentication({ optionsJSON: r.options.publicKey })
          const verified = await auth.finish_passkey_pre_auth({
            pre_auth_id: r.pre_auth_id,
            options: assertion,
          })
          await handleLoginSuccess({
            token: verified.token,
            secureSessionId: verified.secure_session_id,
            secureSessionTTL: verified.secure_session_ttl,
            loginType: 'passkey',
            passkeyRawId: assertion.rawId,
          })
          break
        }
      }
    }).catch(e => {
      if (e.code === 4043) {
        refOTP.value?.clearInput()
      }
    })
  }
  finally {
    loading.value = false
  }
}

const user = useUserStore()

if (user.isLogin) {
  const next = (route.query?.next || '').toString()

  router.push(next && next !== '/'
    ? next
    : '/dashboard/server')
}

watch(() => gettext.current, () => {
  formRef.value?.clearValidate()
})

const has_casdoor = ref(false)
const casdoor_uri = ref('')

async function loadCasdoorURI() {
  const r = await auth.get_casdoor_uri()
  if (r?.uri) {
    has_casdoor.value = true
    casdoor_uri.value = r.uri
  }
}

const has_oidc = ref(false)
const oidc_uri = ref('')

async function loadOIDCURI() {
  const r = await auth.get_oidc_uri()
  if (r?.uri) {
    has_oidc.value = true
    oidc_uri.value = r.uri
  }
}

function loginWithCasdoor() {
  window.location.href = casdoor_uri.value
}

function loginWithOIDC() {
  window.location.href = oidc_uri.value
}

function cancelMFA() {
  mfaPreAuthId.value = ''
  modelRef.password = ''
  // The cookies of the login addresses may be gone: the SSO login that led here
  // cleared its own, and they expire sooner than the second factor does.
  has_casdoor.value = false
  has_oidc.value = false
  loadCasdoorURI()
  loadOIDCURI()
  void router.replace('/login')
}

const searchParams = new URLSearchParams(window.location.search)
const query = route.query
const code = query?.code?.toString() ?? searchParams.get('code')
const state = query?.state?.toString() ?? searchParams.get('state')
const oidcToken = query?.oidc_token?.toString() ?? searchParams.get('oidc_token')
const mfaTicket = query?.mfa_pre_auth?.toString() ?? searchParams.get('mfa_pre_auth')
const ssoError = query?.sso_error?.toString() ?? searchParams.get('sso_error')

if (ssoError) {
  message.error($gettext(ssoError))
  if (window.location.search) {
    const newUrl = window.location.pathname + window.location.hash
    window.history.replaceState(null, '', newUrl)
  }
}

const isSSOCallback = !mfaTicket && !oidcToken && !!code && !!state
const isOIDCCallback = isSSOCallback && state.startsWith('nginx-ui-oidc_')
const isCasdoorCallback = isSSOCallback && !isOIDCCallback

// The answer to a finished login clears the cookie that a login address needs.
// The provider of that login therefore gets its address, and its button, only
// once the login was refused or its second factor was cancelled.
if (!isCasdoorCallback)
  loadCasdoorURI()
if (!isOIDCCallback)
  loadOIDCURI()

async function finishSSOLogin(request: Promise<AuthResponse>, loadURI: () => Promise<void>) {
  loading.value = true
  try {
    await handleSSOResponse(await request)
  }
  catch (e) {
    console.error(e)
    loadURI()
  }
  finally {
    loading.value = false
  }
}

if (mfaTicket) {
  beginMFA(mfaTicket)
}
else if (oidcToken) {
  loading.value = true
  handleLoginSuccess({ token: oidcToken }).finally(() => {
    loading.value = false
  })
}
else if (isOIDCCallback) {
  finishSSOLogin(auth.oidc_login(code, state), loadOIDCURI)
}
else if (isCasdoorCallback) {
  finishSSOLogin(auth.casdoor_login(code, state), loadCasdoorURI)
}

function handleOTPSubmit(code: string, recovery: string) {
  passcode.value = code
  recoveryCode.value = recovery

  nextTick(() => {
    onSubmit()
  })
}

function submitPasskeyRecovery(code = '') {
  recoveryCode.value = code
  return onSubmit()
}

function cancelPasskeyRecovery() {
  canRecoverPasskey.value = false
  recoveryCode.value = ''
  modelRef.password = ''
}

passkey.get_config_status().then(r => {
  passkeyConfigStatus.value = r.status
})

async function handlePasskeyLogin() {
  loading.value = true

  try {
    const begin = await auth.begin_passkey_login()
    const asseResp = await startAuthentication({ optionsJSON: begin.options.publicKey })

    const r = await auth.finish_passkey_login({
      session_id: begin.session_id,
      options: asseResp,
    })

    if (r.token) {
      await handleLoginSuccess({
        token: r.token,
        secureSessionId: r.secure_session_id,
        secureSessionTTL: r.secure_session_ttl,
        loginType: 'passkey',
        passkeyRawId: asseResp.rawId,
      })
    }
  }
  catch (e) {
    console.error(e)
  }
  finally {
    loading.value = false
  }
}
</script>

<template>
  <ALayout>
    <ALayoutContent>
      <div class="login-container">
        <div class="login-form">
          <div class="project-title">
            <h1>Nginx UI</h1>
          </div>

          <div v-if="loading" class="loading-container">
            <ASpin :indicator="loadingIndicator" />
            <div class="loading-text">
              {{ $gettext('Authenticating...') }}
            </div>
          </div>

          <!--
            The two-factor step is rendered outside the credentials form on
            purpose: the OTP component brings its own <form> element so that
            password managers can discover the segmented code fields, and
            nesting forms is invalid HTML.
          -->
          <MFALogin v-else-if="mfaPreAuthId" :pre-auth-id="mfaPreAuthId" @completed="completeMFA" @cancel="cancelMFA" />

          <div v-else-if="enabled2FA">
            <Authorization
              ref="refOTP"
              :two-f-a-status="{
                enabled: true,
                otp_status: true,
                passkey_status: false,
                recovery_codes_generated: true,
                recovery_codes_migration_required: false,
              }"
              @submit-o-t-p="handleOTPSubmit"
            />
          </div>

          <PasskeyRecovery
            v-else-if="canRecoverPasskey"
            @retry="submitPasskeyRecovery()"
            @recover="submitPasskeyRecovery"
            @cancel="cancelPasskeyRecovery"
          />

          <AForm v-else id="components-form-demo-normal-login" ref="formRef" :model="modelRef" :rules="rulesRef">
            <AFormItem name="username">
              <AInput
                v-model:value="modelRef.username"
                :placeholder="$gettext('Username')"
              >
                <template #prefix>
                  <UserOutlined style="color: rgba(0, 0, 0, 0.25)" />
                </template>
              </AInput>
            </AFormItem>
            <AFormItem name="password">
              <AInputPassword
                v-model:value="modelRef.password"
                :placeholder="$gettext('Password')"
              >
                <template #prefix>
                  <LockOutlined style="color: rgba(0, 0, 0, 0.25)" />
                </template>
              </AInputPassword>
            </AFormItem>
            <AButton
              v-if="has_casdoor"
              block
              :loading="loading"
              class="mb-5"
              @click="loginWithCasdoor"
            >
              {{ $gettext('SSO Login') }}
            </AButton>
            <AButton
              v-if="has_oidc"
              block
              :loading="loading"
              class="mb-5"
              @click="loginWithOIDC"
            >
              {{ $gettext('OIDC Login') }}
            </AButton>

            <AFormItem>
              <AButton
                type="primary"
                block
                html-type="submit"
                :loading="loading"
                class="mb-2"
                @click="onSubmit"
              >
                {{ $gettext('Login') }}
              </AButton>

              <div
                v-if="passkeyConfigStatus"
                class="flex flex-col justify-center"
              >
                <ADivider>
                  <div class="text-sm font-normal opacity-75">
                    {{ $gettext('Or') }}
                  </div>
                </ADivider>

                <AButton
                  :disabled="loading"
                  @click="handlePasskeyLogin"
                >
                  <KeyOutlined />
                  {{ $gettext('Sign in with a passkey') }}
                </AButton>
              </div>
            </AFormItem>
          </AForm>
          <div class="footer">
            <p class="mb-4">
              Copyright © 2021 - {{ thisYear }} Nginx UI
            </p>
            <ICP class="mb-4" />
            Language
            <SetLanguage class="inline" />
            <div class="flex justify-center mt-4">
              <SwitchAppearance />
            </div>
          </div>
        </div>

        <!-- Development Debug Panel -->
        <DevDebugPanel :debug-data="debugData">
          <template #default="{ debugData: slotDebugData }">
            <div class="debug-item">
              <span class="debug-label">Loading State:</span>
              <span class="debug-value">{{ (slotDebugData as any).loading ? 'Active' : 'Inactive' }}</span>
            </div>
            <div class="debug-item">
              <span class="debug-label">2FA Enabled:</span>
              <span class="debug-value">{{ (slotDebugData as any).enabled2FA ? 'Yes' : 'No' }}</span>
            </div>
            <div class="debug-item">
              <span class="debug-label">Route Query:</span>
              <pre>{{ JSON.stringify((slotDebugData as any).routeQuery, null, 2) }}</pre>
            </div>
            <div class="debug-item">
              <span class="debug-label">Quick Actions:</span>
              <div class="mt-2">
                <ASpace orientation="vertical" :size="8">
                  <AButton size="small" block @click="toggleDebugLoading">
                    {{ (slotDebugData as any).loading ? 'Stop Loading' : 'Toggle Loading' }}
                  </AButton>
                  <AButton size="small" block @click="simulateLoading">
                    Simulate 3s Loading
                  </AButton>
                  <AButton size="small" block @click="simulate2FA">
                    {{ (slotDebugData as any).enabled2FA ? 'Hide 2FA' : 'Show 2FA' }}
                  </AButton>
                </ASpace>
              </div>
            </div>
          </template>
        </DevDebugPanel>
      </div>
    </ALayoutContent>
  </ALayout>
</template>

<style lang="less" scoped>
.ant-layout-content {
  background: #fff;
}

.dark .ant-layout-content {
  background: transparent;
}

.login-container {
  display: flex;
  align-items: center;
  justify-content: center;
  // min-height rather than a fixed height: when the form is taller than the
  // viewport, a centred flex container pushes the overflow out of both ends and
  // the page background stops covering it.
  min-height: 100vh;
  padding: 24px 0;

  .login-form {
    max-width: 420px;
    width: 80%;

    .project-title {
      margin: 50px;

      h1 {
        font-size: 50px;
        font-weight: 100;
        text-align: center;
      }
    }

    .anticon {
      color: #a8a5a5 !important;
    }

    .loading-container {
      display: flex;
      flex-direction: column;
      align-items: center;
      justify-content: center;
      padding: 80px 20px;
      text-align: center;

      .loading-text {
        margin-top: 16px;
        font-size: 16px;
        color: rgba(0, 0, 0, 0.65);
      }
    }

    .dark .loading-container .loading-text {
      color: rgba(255, 255, 255, 0.65);
    }

    .footer {
      padding: 30px 20px;
      text-align: center;
      font-size: 14px;
    }
  }
}
</style>
