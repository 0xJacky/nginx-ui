import { autoAnimatePlugin } from '@formkit/auto-animate/vue'
import { setMarketText } from '@nginxui/plugin-market-ui'
import { createCosyProConfig } from '@uozi-admin/curd'
import { createRequestConfig } from '@uozi-admin/request'
import { createPinia } from 'pinia'
import piniaPluginPersistedstate from 'pinia-plugin-persistedstate'
import { createApp } from 'vue'
import VueDOMPurifyHTML from 'vue-dompurify-html'
import { curdLocaleForHost, registerCurdTranslationsHost } from '@/language/curdLocale'
import { getBrowserLanguage } from '@/lib/helper'
import { normalizeLanguageCode } from '@/lib/helper/i18n'
import { setupInterceptors } from '@/lib/http/interceptors'
import { initPWAThemeColor, watchThemeChanges } from '@/lib/pwa'
import { installPaneBridge } from '@/lib/workspace/bridge'
import { paneTabId } from '@/lib/workspace/env'
import { useSettingsStore, useUserStore } from '@/pinia'
import { installSharedRuntime } from '@/plugin'
import i18n from '../i18n.json'
import App from './App.vue'
import gettext from './gettext'
import router from './routes'
import '@nginxui/plugin-market-ui/style.css'
import '@uozi-admin/curd/dist/index.css'
import 'virtual:uno.css'

const pinia = createPinia()

// The marketplace views translate with the catalogs of this app.
setMarketText((msgid, params) => gettext.$gettext(msgid, params))

const app = createApp(App)

function setupTranslations() {
  return Object.keys(i18n).reduce((acc, cur) => {
    acc[cur] = gettext.translations[cur]
    return acc
  }, {})
}

createRequestConfig({
  baseURL: './api',
})

pinia.use(piniaPluginPersistedstate)

app.use(pinia)
  .use(gettext)
  .use(VueDOMPurifyHTML, {
    hooks: {
      uponSanitizeElement: (node, data) => {
        if (node.tagName && node.tagName.toLowerCase() === 'think') {
          data.allowedTags.think = true
        }
      },
    },
  })
  .use(setupInterceptors)
  .use(createCosyProConfig({
    // curd 6 accepts a reactive locale source, so its built-in copy follows the
    // language the user picked instead of being pinned to a single locale.
    locale: () => gettext.current,
    i18n: {
      legacy: false,
      locale: curdLocaleForHost(gettext.current),
      // Curd locale keys use BCP-47 casing, so its built-in English bundle
      // lives under en-US and is the fallback.
      fallbackLocale: 'en-US',
      messages: setupTranslations(),
    },
    time: {
      timestamp: false,
    },
    selector: {
      omitZeroString: true,
    },
  }))

// Curd creates its own vue-i18n instance while installing; keep a handle so
// catalogs fetched later can replace its built-in English copy.
registerCurdTranslationsHost(app)

// after pinia created
const settings = useSettingsStore()
const user = useUserStore()

// Restore catalog codes from the persisted setting: an old zh-CN value would
// otherwise select no catalog at all. If the user has never selected a
// language, detect it from the browser and remember the choice as if they had
// set it manually. They can still change it later via the language selector.
// Fallback to English if no supported language matches.
const storedLanguage = normalizeLanguageCode(settings.language)
if (storedLanguage) {
  settings.set_language(storedLanguage)
}
else {
  settings.set_language(getBrowserLanguage() || 'en')
}

// A restored login applies the language stored with the user profile once, so
// a reload follows the database choice without going through the login form.
if (user.isLogin)
  user.restoreLanguage()

// Publish the shared runtime before mounting so a plugin bundle injected by
// the loader always finds window.NginxUI in place.
installSharedRuntime()

app.use(router).use(autoAnimatePlugin).mount('#app')

// Inside the workspace, keep the shell informed about this pane.
if (paneTabId !== null)
  installPaneBridge(paneTabId, router)

// Initialize PWA theme color functionality after app is mounted
nextTick(() => {
  initPWAThemeColor()
  watchThemeChanges()
})

export default app
