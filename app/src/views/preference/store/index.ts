import type { MarketplaceConsentStatus } from '@/api/plugin_marketplace'
import type { SavableSettingsSection, Settings } from '@/api/settings'
import type { CosyError } from '@/lib/http/types'
import settings, { SAVABLE_SETTINGS_SECTIONS } from '@/api/settings'
import { use2FAModal } from '@/components/TwoFA'
import { useMFAManagement } from '@/components/TwoFA/useMFAManagement'
import { useGlobalApp } from '@/composables/useGlobalApp'
import { useMarketplaceConsent } from '@/composables/useMarketplaceConsent'
import { isTwoFactorCancelled, translateError } from '@/lib/http/error'
import { normalizeHttpError } from '@/lib/http/normalizeError'
import { useSettingsStore, useUserStore } from '@/pinia'
import { collectChangedPaths, copyPaths } from '@/utils/changedPaths'
import { tabSettingsSections } from '../sections'

// Settings are plain JSON, so a JSON round trip is a safe deep clone.
function cloneSettings<T>(value: T): T {
  return JSON.parse(JSON.stringify(value))
}

function isSavableSection(value: string): value is SavableSettingsSection {
  return (SAVABLE_SETTINGS_SECTIONS as readonly string[]).includes(value)
}

// Data a tab stores outside the settings file, saved together with it.
interface TabSaver {
  save: () => Promise<string | undefined>
  // Dot path reported as changed while isDirty is true, such as openai.chat_models.
  path?: string
  isDirty?: () => boolean
  discard?: () => void
}

// Flattens a validation error map such as {ip_white_list: {0: "ip"}} into the
// paths of the invalid fields.
function invalidFieldPaths(errors: unknown, prefix = ''): string[] {
  if (!errors || typeof errors !== 'object') {
    return prefix
      ? [prefix]
      : []
  }

  return Object.entries(errors).flatMap(([key, value]) =>
    invalidFieldPaths(value, prefix
      ? `${prefix}.${key}`
      : key))
}

interface SectionSaveResult {
  section: SavableSettingsSection
  error?: string
}

const useSystemSettingsStore = defineStore('systemSettings', () => {
  const { message } = useGlobalApp()
  const authorizeMFA = useMFAManagement()

  const data = ref<Settings>({
    app: {
      page_size: 10,
      jwt_secret: '',
    },
    server: {
      host: '0.0.0.0',
      port: 9000,
      run_mode: 'debug',
      enable_https: false,
      ssl_cert: '',
      ssl_key: '',
      enable_h2: false,
      enable_h3: false,
    },
    listener: {
      unix_socket: '',
      socket_mode: '',
    },
    database: {
      name: '',
    },
    auth: {
      mfa_required: false,
      mfa_required_for_sso: false,
      ip_white_list: [],
      ban_threshold_minutes: 10,
      max_attempts: 10,
    },
    casdoor: {
      endpoint: '',
      client_id: '',
      client_secret: '',
      certificate_path: '',
      organization: '',
      application: '',
      redirect_uri: '',
    },
    oidc: {
      client_id: '',
      client_secret: '',
      endpoint: '',
      redirect_uri: '',
      scopes: '',
      identifier: '',
      trust_unverified_email: false,
      auto_create_user: false,
      groups_claim: '',
      allowed_groups: [],
      admin_groups: [],
    },
    cert: {
      email: '',
      ca_dir: '',
      renewal_interval: 30,
      renew_after_issuance_days: 0,
      http_challenge_port: '9180',
    },
    http: {
      github_proxy: '',
      http_proxy: '',
      insecure_skip_verify: false,
    },
    logrotate: {
      enabled: false,
      cmd: '',
      interval: 1440,
    },
    nginx: {
      access_log_path: '',
      error_log_path: '',
      config_dir: '',
      config_path: '',
      sbin_path: '',
      log_dir_white_list: [],
      pid_path: '',
      test_config_cmd: '',
      reload_cmd: '',
      restart_cmd: '',
      stub_status_port: 51820,
      container_name: '',
    },
    nginx_log: {
      indexing_enabled: false,
      index_path: '',
      index_custom_mmdb: '',
      geo_map_path: '',
    },
    node: {
      name: '',
      secret: '',
      instance_id: '',
      skip_installation: false,
      demo: false,
      icp_number: '',
      public_security_number: '',
    },
    openai: {
      provider: 'openai',
      model: '',
      base_url: '',
      proxy: '',
      token: '',
      api_type: 'OPEN_AI',
      enable_code_completion: false,
      code_completion_model: '',
    },
    terminal: {
      start_cmd: '',
    },
    webauthn: {
      rp_display_name: '',
      rpid: '',
      rp_origins: [],
    },
    site_check: {
      enabled: true,
      concurrency: 5,
      interval_seconds: 300,
    },
    upstream_check: {
      enabled: true,
      interval_seconds: 30,
    },
  })
  const errors = ref<Record<string, Record<string, string>>>({})
  const savedEnableHTTPS = ref(false)
  const isSaving = ref(false)
  const isLoaded = ref(false)
  // Copy of the settings as loaded or last saved, used to find unsaved changes.
  const snapshot = ref<Settings>()

  // Saves a tab runs besides its settings sections, for data stored outside
  // the settings file. Each resolves to an error message, or undefined.
  const tabSavers = shallowReactive(new Map<string, TabSaver>())

  function registerTabSaver(tab: string, saver: TabSaver | TabSaver['save']) {
    const entry = typeof saver === 'function'
      ? { save: saver }
      : saver
    tabSavers.set(tab, entry)
    return () => {
      if (tabSavers.get(tab) === entry)
        tabSavers.delete(tab)
    }
  }

  const dirtyTabSavers = computed(() => [
    ...tabSavers.entries(),
  ]
    .filter(([, saver]) => saver.isDirty?.()))

  const changedPaths = computed(() => {
    const paths = snapshot.value
      ? collectChangedPaths(snapshot.value, data.value)
      : []
    for (const [tab, saver] of dirtyTabSavers.value)
      paths.push(saver.path ?? tab)
    return paths
  })
  const isDirty = computed(() => changedPaths.value.length > 0)

  // Savable sections that hold at least one unsaved change.
  const dirtySections = computed(() => {
    const sections = new Set<SavableSettingsSection>()
    for (const path of changedPaths.value) {
      const section = path.split('.')[0]
      if (isSavableSection(section))
        sections.add(section)
    }
    return [...sections]
  })

  async function getSettings(): Promise<boolean> {
    try {
      const r = await settings.get()
      savedEnableHTTPS.value = r.server.enable_https
      data.value = r
      snapshot.value = cloneSettings(r)
      errors.value = {}
      isLoaded.value = true
      return true
    }
    catch (err) {
      console.error('Failed to load settings:', err)
      return false
    }
  }

  function normalizeBeforeSave() {
    // The port input yields a number, or null once cleared; the API takes a
    // string, and an empty one stands for the default port.
    data.value.cert.http_challenge_port = String(data.value.cert.http_challenge_port ?? '')
    // A cleared input yields null, which the API would ignore: it means off.
    data.value.cert.renew_after_issuance_days ??= 0
  }

  async function saveSection(section: SavableSettingsSection): Promise<SectionSaveResult> {
    try {
      const r = await settings.saveSection(section, data.value[section], { skipErrHandling: true })
      data.value[section] = r as never
      if (snapshot.value)
        snapshot.value[section] = cloneSettings(r) as never
      delete errors.value[section]
      return { section }
    }
    catch (err) {
      if (isTwoFactorCancelled(err))
        return { section, error: '' }

      const cosyError = normalizeHttpError(err) as CosyError & { errors?: Record<string, string> }
      errors.value[section] = cosyError.errors ?? {}

      // Not every tab shows field errors inline, so name the fields
      const fields = invalidFieldPaths(cosyError.errors)
      if (fields.length) {
        return {
          section,
          error: $gettext('Invalid settings: %{fields}', {
            fields: fields.join(', '),
          }),
        }
      }

      return { section, error: await translateError(cosyError) }
    }
  }

  // Saves the given sections, or every section with unsaved changes. Each
  // section is its own request, so a failure is reported against the fields
  // it belongs to and the sections that did save stay saved.
  async function save(tab?: string) {
    const sections = tab
      ? tabSettingsSections(tab)
      : dirtySections.value
    const savers = tab
      ? [
          tabSavers.get(tab),
        ].filter((saver): saver is TabSaver => !!saver)
      : dirtyTabSavers.value.map(([, saver]) => saver)
    if (!data.value || isSaving.value || (sections.length === 0 && savers.length === 0))
      return

    const hasMFAPolicyChanged = sections.includes('auth') && snapshot.value
      && (data.value.auth.mfa_required !== snapshot.value.auth.mfa_required
        || data.value.auth.mfa_required_for_sso !== snapshot.value.auth.mfa_required_for_sso)
    if (hasMFAPolicyChanged && !await authorizeMFA())
      return

    normalizeBeforeSave()

    const otpModal = use2FAModal()

    try {
      await otpModal.open()
    }
    catch {
      // User cancelled 2FA or the preflight check failed — abort save silently
      return
    }

    const hasHTTPSChanged = sections.includes('server')
      && data.value.server.enable_https !== savedEnableHTTPS.value

    isSaving.value = true
    try {
      const [results, saverErrors] = await Promise.all([
        Promise.all(sections.map(saveSection)),
        Promise.all(savers.map(saver => saver.save())),
      ])
      const failed: { error?: string }[] = results.filter(result => result.error !== undefined)
      for (const error of saverErrors) {
        if (error !== undefined)
          failed.push({ error })
      }

      // A dismissed 2FA prompt is not an error worth reporting
      if (failed.some(result => result.error === ''))
        return

      if (failed.length) {
        failed.forEach(result => message.error(result.error!))
        return
      }

      // The reminder for accounts without a second factor follows the policy.
      if (hasMFAPolicyChanged)
        void useUserStore().refreshTwoFAStatus()

      // The plugins page, the prompt and the notice read the stored answer
      // again; an older node still saves the marketplace switch here.
      if (sections.includes('plugin'))
        void useMarketplaceConsent().refresh()

      const settingsStore = useSettingsStore()
      const { server_name } = storeToRefs(settingsStore)
      if (sections.includes('node') && !settingsStore.is_remote)
        server_name.value = data.value.node.name

      if (sections.includes('server')) {
        savedEnableHTTPS.value = data.value.server.enable_https

        const expectedProtocol = data.value.server.enable_https ? 'https:' : 'http:'
        if (hasHTTPSChanged && window.location.protocol !== expectedProtocol) {
          const redirectURL = new URL(window.location.href)
          redirectURL.protocol = expectedProtocol
          window.location.replace(redirectURL)
          return
        }
      }

      message.success($gettext('Save successfully'))
    }
    finally {
      isSaving.value = false
    }
  }

  // Drops every unsaved change and restores the loaded values.
  function discard() {
    if (!snapshot.value)
      return
    data.value = cloneSettings(snapshot.value)
    for (const saver of tabSavers.values())
      saver.discard?.()
    errors.value = {}
  }

  // Marks the given paths as saved after a flow that stores them on its own,
  // such as the nginx control editor, without hiding other pending changes.
  function markSaved(paths: string[]) {
    if (!snapshot.value)
      return
    copyPaths(snapshot.value, data.value, paths)
  }

  // Applies an answer to the marketplace disclosure, which is recorded
  // outside the settings save. The loaded switch is brought in line with the
  // node, so the page does not count it as an unsaved change. The node keeps
  // its switch whatever a save sends back.
  function syncMarketplaceConsent(status: Pick<MarketplaceConsentStatus, 'enabled' | 'state'>) {
    const saved = snapshot.value?.plugin
    const edited = data.value.plugin
    if (!saved || !edited)
      return
    // The switch only follows when it changed on the node, so an unsaved
    // edit survives an answer that left it alone, such as a dismissed notice.
    if (saved.marketplace_enabled !== status.enabled) {
      saved.marketplace_enabled = status.enabled
      edited.marketplace_enabled = status.enabled
    }
    saved.marketplace_consent = status.state
    edited.marketplace_consent = status.state
  }

  return {
    data,
    errors,
    snapshot,
    isSaving,
    isLoaded,
    changedPaths,
    isDirty,
    registerTabSaver,
    getSettings,
    save,
    discard,
    markSaved,
    syncMarketplaceConsent,
  }
})

export default useSystemSettingsStore
