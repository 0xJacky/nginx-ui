import type { NginxUIGlobal, NginxUIPlugin, SharedRuntime } from './types'
import * as pinia from 'pinia'
import * as vue from 'vue'
import * as vueRouter from 'vue-router'
import { listDnsCredentials } from '@/components/DnsCredentialEditor/listDnsCredentials'
import { openDnsCredentialEditor } from '@/components/DnsCredentialEditor/openDnsCredentialEditor'
import gettext from '@/gettext'
import version from '@/version.json'
import { chunkLoader } from './chunks'
import { defineEchartsMembers, importHostEcharts } from './echarts'

/**
 * Definitions handed over by bundles that already executed. The loader takes
 * one out right after the matching `<script>` finished loading.
 */
const pendingPlugins = new Map<string, NginxUIPlugin>()

/** Called by a plugin bundle as `window.NginxUI.registerPlugin(id, definition)`. */
function registerPlugin(id: string, definition: NginxUIPlugin) {
  if (!id || typeof definition?.setup !== 'function') {
    console.warn('[plugin] registerPlugin ignored: an id and a setup function are required')
    return
  }

  pendingPlugins.set(id, definition)
}

/** Removes and returns the definition a bundle registered for `id`. */
export function takePendingPlugin(id: string): NginxUIPlugin | undefined {
  const definition = pendingPlugins.get(id)
  pendingPlugins.delete(id)
  return definition
}

/** The libraries `loadSharedLibraries` adds to the shared runtime. */
type LibraryName = 'antdvNext' | 'antdvIcons' | 'vueuse'

let libraries: Promise<void> | undefined

/**
 * Loads the complete UI libraries for plugin bundles. The host only ships the
 * components and icons it uses itself, so a page without plugins never
 * downloads the rest. Bundles read these members while they execute: await
 * this before running one.
 */
export function loadSharedLibraries(): Promise<void> {
  libraries ??= import('./libraries').then(({ antdvNext, antdvIcons, vueuse }) => {
    const loaded: Pick<SharedRuntime, LibraryName> = { antdvNext, antdvIcons, vueuse }
    Object.assign(window.NginxUI!.shared, loaded)
  }).catch(error => {
    // A failed download is tried again with the next plugin.
    libraries = undefined
    throw error
  })
  return libraries
}

/**
 * Publishes the host runtime on `window.NginxUI`.
 *
 * Plugin bundles are built as IIFEs whose externals map onto these namespaces,
 * so they run against the host's own Vue, router, store and UI library.
 */
export function installSharedRuntime() {
  const runtime: Omit<SharedRuntime, LibraryName> = {
    vue,
    vueRouter,
    pinia,
    gettext,
    versions: __NGINX_UI_SHARED_VERSIONS__,
    // Host dialogs and lookups for plugins. `openDnsCredentialEditor` lets a
    // certificate form create a DNS credential in place and select it
    // afterwards; `listDnsCredentials` offers the stored ones without their
    // secrets, so such a form needs no `core_api`.
    ui: {
      openDnsCredentialEditor,
      listDnsCredentials,
    },
  }

  const shared: NginxUIGlobal = {
    version: version.version,
    // loadSharedLibraries adds the rest before the first bundle runs.
    shared: runtime as SharedRuntime,
    registerPlugin,
    registerChunk: chunkLoader.registerChunk,
  }

  // ECharts and vue-echarts load on first call, never with the page, so they
  // stay out of the entry chunk for the host and for plugins.
  defineEchartsMembers(shared.shared, importHostEcharts)

  window.NginxUI = shared

  return shared
}
