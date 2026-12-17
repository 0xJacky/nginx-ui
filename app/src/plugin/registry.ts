import type { Component } from 'vue'
import type { RouteMeta, RouteRecordRaw } from 'vue-router'
import type {
  PluginHostState,
  PluginRegistry,
  RegisterRouteOptions,
  RegisterSlotOptions,
  SlotName,
} from './types'
import type { PluginManifest, WebappEntry } from '@/api/plugin'
import { http } from '@uozi-admin/request'
import { localizedPluginName } from '@/api/plugin'
import { listDnsCredentials } from '@/components/DnsCredentialEditor/listDnsCredentials'
import gettext from '@/gettext'
import { useSettingsStore, useUserStore } from '@/pinia'
import router from '@/routes'
import { chunkLoader } from './chunks'
import { coreHttpFor } from './coreHttp'
import { createPluginHttp } from './pluginHttp'
import { trackPluginRoute } from './routeRemovers'
import { usePluginStore } from './store'
import { buildPluginWebSocketUrl } from './wsUrl'

/** Route name plugin routes are attached to, i.e. the authenticated layout. */
const LAYOUT_ROUTE_NAME = 'Home'

/** Read-only projection of the host state, without handing over any store. */
function createHostState(): PluginHostState {
  const settings = useSettingsStore()
  const user = useUserStore()

  const state = reactive({
    theme: computed(() => (settings.theme === 'dark'
      ? 'dark'
      : 'light')),
    locale: computed(() => gettext.current),
    nodeId: computed(() => settings.node.id),
    username: computed(() => user.info?.name ?? ''),
  })

  return readonly(state) as PluginHostState
}

/**
 * Builds the object a plugin bundle receives in `setup()`.
 *
 * Everything a plugin registers is tagged with its id so the host can tell
 * contributions apart when one of them misbehaves.
 */
export function createRegistry(
  pluginId: string,
  manifest: PluginManifest,
  webapp?: Pick<WebappEntry, 'version' | 'chunks'>,
): PluginRegistry {
  const store = usePluginStore()
  const pluginHttp = createPluginHttp(pluginId)
  const host = createHostState()

  function registerRoute(route: RouteRecordRaw, options: RegisterRouteOptions = {}) {
    const meta: RouteMeta = {
      ...(route.meta ?? {}),
      name: route.meta?.name ?? (() => localizedPluginName(manifest, gettext.current) || pluginId),
      pluginId,
      pluginParent: options.parent,
      pluginOrder: options.order ?? 0,
    }

    const record = { ...route, meta } as RouteRecordRaw

    trackPluginRoute(pluginId, router.addRoute(LAYOUT_ROUTE_NAME, record))
    store.addRoute(record)
  }

  function registerSlot(slot: SlotName, component: Component, options: RegisterSlotOptions = {}) {
    store.addSlot(slot, pluginId, component, options)
  }

  function registerTranslations(locale: string, messages: Record<string, string>) {
    if (!locale || !messages)
      return

    // Replacing the whole language entry keeps the assignment reactive, which
    // a nested mutation on the gettext translations object would not be.
    gettext.translations[locale] = {
      ...(gettext.translations[locale] ?? {}),
      ...messages,
    }
  }

  function registerSettingsPanel(component: Component) {
    store.setSettingsPanel(pluginId, component)
  }

  function loadChunk(name: string) {
    return chunkLoader.loadChunk({
      pluginId,
      version: webapp?.version ?? manifest.version,
      chunks: webapp?.chunks,
    }, name)
  }

  function wsUrl(path: string) {
    const user = useUserStore()
    const settings = useSettingsStore()

    if (!user.shortToken)
      void user.ensureShortToken()

    return buildPluginWebSocketUrl(pluginId, path, {
      shortToken: user.shortToken,
      nodeId: settings.node.id,
    })
  }

  return {
    registerRoute,
    registerSlot,
    registerTranslations,
    registerSettingsPanel,
    loadChunk,
    http: pluginHttp,
    wsUrl,
    coreHttp: coreHttpFor(pluginId, manifest.permissions, http, { listDnsCredentials }),
    manifest,
    host,
  }
}
