import type { SlotContext, SlotRegistration } from '@/plugin/types'
import { collectSlotsByPrefix, SITE_EDIT_TAB_SLOT_PREFIX } from '@/plugin/slots'

/** Context the host passes to `site.edit.tab:{key}`. */
export interface SiteEditTabContext extends SlotContext {
  siteName: string
}

/** One tab a plugin adds to the side panel of the site editor. */
export interface SiteEditPluginTab {
  /** Tab key, distinct from the built-in tabs and from those of other plugins. */
  key: string
  /** English source string of the title. */
  label: string
  registration: SlotRegistration
}

/**
 * The plugin tabs of a site in display order. Plugins do not know each other,
 * so equal slot keys of two plugins make two tabs; a plugin that registers one
 * key twice gets the first.
 */
export function siteEditPluginTabs(
  slots: Record<string, SlotRegistration[]>,
  context: SiteEditTabContext,
): SiteEditPluginTab[] {
  // Nothing to configure before the site is known
  if (!context.siteName)
    return []

  const tabs = new Map<string, SiteEditPluginTab>()

  for (const { key: slotKey, registration } of collectSlotsByPrefix(slots, SITE_EDIT_TAB_SLOT_PREFIX, context)) {
    const key = `plugin:${registration.pluginId}:${slotKey}`
    if (!tabs.has(key))
      tabs.set(key, { key, label: registration.label ?? slotKey, registration })
  }

  return [
    ...tabs.values(),
  ]
}
