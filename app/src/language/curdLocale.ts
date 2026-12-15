import { DEFAULT_CONFIG } from '@uozi-admin/curd'
import { normalizeLanguageCode } from '@/lib/helper/i18n'

/**
 * Curd ships its UI copy in its own vue-i18n instance, which is created while
 * the app installs createCosyProConfig. Its built-in locales only cover
 * zh-CN, zh-HK, zh-TW and en-US, and its default messages are English. This
 * module replaces those messages after a host catalog loads, translating the
 * English token values through the host catalog while keeping curd's token
 * keys and BCP-47 locale casing (zh-CN, zh-TW, en-US). A key the host catalog
 * does not translate keeps its native bundle copy for the two Chinese
 * locales, so curd strings the host catalogs lack still read as Chinese.
 */

type CurdMessages = Record<string, unknown>

interface CurdComposer {
  setLocaleMessage: (locale: string, messages: CurdMessages) => void
  locale?: { value: string }
}

interface CurdI18nInstance {
  global?: CurdComposer
}

/** Shape of the Vue app that holds the installed vue-i18n instance. */
interface VueAppWithI18n {
  __VUE_I18N_SYMBOL__?: symbol
  _context?: {
    provides?: Record<PropertyKey, unknown>
  }
}

const CURD_ENGLISH_LOCALE = 'en-US'

/** Host catalog codes that curd understands natively; everything else uses en-US as its locale slot. */
const CURD_NATIVE_LOCALE: Record<string, string> = {
  zh_CN: 'zh-CN',
  zh_TW: 'zh-TW',
}

function cloneMessageTree(value: unknown): unknown {
  if (Array.isArray(value))
    return value.map(item => cloneMessageTree(item))
  if (value && typeof value === 'object') {
    return Object.fromEntries(
      Object.entries(value).map(([key, item]) => [
        key,
        cloneMessageTree(item),
      ]),
    )
  }
  return value
}

function translateMessageTree(
  source: CurdMessages,
  catalog: Record<string, unknown>,
  fallback?: CurdMessages,
): CurdMessages {
  const result: CurdMessages = {}
  for (const [key, value] of Object.entries(source)) {
    if (typeof value === 'string') {
      const translated = catalog[value]
      if (typeof translated === 'string' && translated !== '') {
        result[key] = translated
        continue
      }
      const native = fallback?.[key]
      result[key] = typeof native === 'string' && native !== ''
        ? native
        : value
      continue
    }
    if (value && typeof value === 'object' && !Array.isArray(value)) {
      const nativeChild = fallback?.[key]
      result[key] = translateMessageTree(
        value as CurdMessages,
        catalog,
        nativeChild && typeof nativeChild === 'object' && !Array.isArray(nativeChild)
          ? nativeChild as CurdMessages
          : undefined,
      )
      continue
    }
    result[key] = value
  }
  return result
}

const defaultMessages = (DEFAULT_CONFIG.i18n?.messages ?? {}) as unknown as Record<string, CurdMessages>
const defaultEnglishMessages = defaultMessages[CURD_ENGLISH_LOCALE] ?? {}

let composer: CurdComposer | undefined
const pendingMessages: { locale: string, messages: CurdMessages }[] = []

function setLocaleMessage(locale: string, messages: CurdMessages) {
  if (!composer) {
    pendingMessages.push({ locale, messages })
    return
  }
  composer.setLocaleMessage(locale, messages)
  // Keep the composer on the locale it just received; curd components also
  // sync it through their own locale source, to the same key.
  if (composer.locale)
    composer.locale.value = locale
}

/** Captures the vue-i18n instance curd installed, so later catalog loads can reach it. */
export function registerCurdTranslationsHost(app: unknown): void {
  const host = app as VueAppWithI18n | undefined
  const symbol = host?.__VUE_I18N_SYMBOL__
  const provided = symbol && host?._context?.provides
    ? host._context.provides[symbol]
    : undefined
  composer = (provided as CurdI18nInstance | undefined)?.global

  if (!composer)
    return
  for (const entry of pendingMessages.splice(0))
    setLocaleMessage(entry.locale, entry.messages)
}

/**
 * Locale key curd expects for a host language. Only the two Chinese catalogs
 * have a native slot; every other host language resolves to en-US, which
 * carries the translated copy.
 */
export function curdLocaleForHost(locale: string): string {
  const code = normalizeLanguageCode(locale) || 'en'
  return CURD_NATIVE_LOCALE[code] ?? CURD_ENGLISH_LOCALE
}

/**
 * Applies host catalog translations to curd's built-in messages. Curd maps
 * every supported host language other than the two Chinese catalogs to
 * en-US, so that slot carries the translated copy for those languages. The
 * Chinese locales keep curd's native bundle as their per-key fallback: only
 * keys the host catalog translates are overlaid on it.
 */
export function applyCurdTranslations(locale: string, catalog: Record<string, unknown> = {}): void {
  const code = normalizeLanguageCode(locale) || 'en'
  const curdLocale = curdLocaleForHost(code)
  const english = cloneMessageTree(defaultEnglishMessages) as CurdMessages
  const native = curdLocale === CURD_ENGLISH_LOCALE
    ? undefined
    : defaultMessages[curdLocale]

  // Reset the fallback first, then activate the target locale: setLocaleMessage
  // also switches the composer, so the native Chinese locale must be the last
  // write or the UI would end up on en-US. The reset also keeps a Chinese UI
  // from mixing in a stale translated fallback left by another language.
  if (curdLocale !== CURD_ENGLISH_LOCALE)
    setLocaleMessage(CURD_ENGLISH_LOCALE, english)

  setLocaleMessage(
    curdLocale,
    code === 'en'
      ? english
      : translateMessageTree(english, catalog, native),
  )
}
