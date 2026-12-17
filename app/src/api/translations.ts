import type { RouteLocationNormalizedLoadedGeneric } from 'vue-router'
import gettext from '@/gettext'
import { applyCurdTranslations } from '@/language/curdLocale'
import { normalizeLanguageCode } from '@/lib/helper/i18n'
import { setHostTranslations } from '@/plugin/translations'

/** A stalled catalog request must not hold up login navigation indefinitely. */
const CATALOG_TIMEOUT_MS = 5_000

/**
 * Fetches and parses one catalog under a single deadline. The race covers
 * browsers or mocks whose fetch ignores the abort signal: the deadline rejects
 * no matter where the read stalls, while the controller still cancels a real
 * request as soon as the deadline passes. Non-OK responses resolve undefined.
 */
async function fetchCatalogWithTimeout(url: string, language: string): Promise<unknown> {
  const controller = new AbortController()
  let timer: ReturnType<typeof setTimeout> | undefined
  try {
    const timeout = new Promise<never>((_, reject) => {
      timer = setTimeout(() => {
        controller.abort()
        reject(new Error(`Translation catalog request timed out: ${language}`))
      }, CATALOG_TIMEOUT_MS)
    })
    // The body read shares the request deadline: a response whose body stalls
    // must not outlive the timer. The async function converts a synchronous
    // json() throw into a rejection the race already handles.
    const read = (async () => {
      const response = await fetch(url, { signal: controller.signal })
      if (!response.ok)
        return undefined
      return await response.json()
    })()
    return await Promise.race([read, timeout])
  }
  finally {
    if (timer !== undefined)
      clearTimeout(timer)
  }
}

/**
 * Fetches one host catalog. Any failure (HTTP, JSON, network, timeout)
 * resolves undefined so callers keep the catalog and language they already
 * show; login navigation must never be blocked by a translation request.
 */
export async function fetchTranslationCatalog(language: string): Promise<Record<string, unknown> | undefined> {
  try {
    const catalog = await fetchCatalogWithTimeout(
      `${import.meta.env?.VITE_API_ROOT ?? ''}/translation/${language}`,
      language,
    )
    if (!catalog || typeof catalog !== 'object' || Array.isArray(catalog))
      return undefined
    return catalog as Record<string, unknown>
  }
  catch {
    console.warn(`Failed to load translation catalog: ${language}`)
    return undefined
  }
}

export default async function loadTranslations(route: RouteLocationNormalizedLoadedGeneric) {
  // The catalogs are keyed by the project codes (zh_CN, zh_TW, ...), while a
  // persisted or user-profile language may be a BCP-47 tag such as zh-CN.
  // Normalize before both the request and the catalog lookup.
  const language = normalizeLanguageCode(gettext.current) || 'en'

  if (language !== 'en') {
    const catalog = await fetchTranslationCatalog(language)
    if (catalog) {
      setHostTranslations(language, catalog as Record<string, string>)

      // A response for a language the user already left must not replace the
      // current curd copy.
      if (normalizeLanguageCode(gettext.current) === language)
        applyCurdTranslations(language, catalog)

      if (route?.meta?.name)
        document.title = `${route.meta.name?.()} | Nginx UI`
    }
  }
  else {
    applyCurdTranslations('en')
  }

  watch(() => route, () => {
    if (route?.meta?.name)
      document.title = `${route.meta.name?.()} | Nginx UI`
  })
}
