import gettext from '@/gettext'

/**
 * Plugin translations are kept apart from the host catalog, because loading a
 * language replaces the whole entry in `gettext.translations` and would
 * otherwise drop everything a plugin registered.
 */
const pluginLayers = new Map<string, Map<string, Record<string, string>>>()
const hostCatalogs = new Map<string, Record<string, string>>()

function mergeLocale(locale: string) {
  // English strings are the msgids themselves, so they need no lookup.
  if (locale === 'en')
    return

  const host = hostCatalogs.get(locale)
  // Plugin-only content must not appear before the host catalog exists: gettext
  // falls back to the msgid until the language has been loaded.
  if (!host)
    return

  const merged: Record<string, string> = {}

  // Plugin ids apply in descending order, so the lowest id is applied last and
  // wins among plugins; the host catalog applies after them, so host UI strings
  // win over plugin layers. Empty translations fall through to the next source.
  const pluginIds = [
    ...pluginLayers.keys(),
  ].sort()
  for (let i = pluginIds.length - 1; i >= 0; i--) {
    const layer = pluginLayers.get(pluginIds[i])?.get(locale)
    if (!layer)
      continue

    for (const [msgid, value] of Object.entries(layer)) {
      if (value !== '')
        merged[msgid] = value
    }
  }

  for (const [msgid, value] of Object.entries(host)) {
    if (value !== '')
      merged[msgid] = value
  }

  // Replacing the whole language entry keeps the assignment reactive, which a
  // nested mutation on the gettext translations object would not be.
  gettext.translations[locale] = merged
}

/** Adds a plugin's translations for one language to its own layer. */
export function registerPluginTranslations(
  pluginId: string,
  locale: string,
  messages: Record<string, string>,
) {
  if (!pluginId || !locale || !messages || Object.keys(messages).length === 0)
    return

  const layers = pluginLayers.get(pluginId) ?? new Map<string, Record<string, string>>()
  pluginLayers.set(pluginId, layers)
  layers.set(locale, {
    ...layers.get(locale),
    ...messages,
  })

  if (locale === gettext.current)
    mergeLocale(locale)
}

/** Removes every translation a plugin registered, for example after unload. */
export function unregisterPluginTranslations(pluginId: string) {
  if (!pluginLayers.delete(pluginId))
    return

  mergeLocale(gettext.current)
}

/** Stores the catalog of a language loaded from the host and reapplies it. */
export function setHostTranslations(locale: string, messages: Record<string, string>) {
  if (locale === 'en')
    return

  hostCatalogs.set(locale, messages)

  if (locale === gettext.current)
    mergeLocale(locale)
}
