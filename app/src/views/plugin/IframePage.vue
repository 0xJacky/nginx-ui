<script setup lang="ts">
import { useEventListener } from '@vueuse/core'
import { isAxiosError } from 'axios'
import { useSettingsStore } from '@/pinia'
import {
  buildPageHttpRejection,
  isResponseFromPlugin,
  PAGE_HTTP_MESSAGE,
  PAGE_THEME_MESSAGE,
  parsePageHttpRequest,
  resolvePluginHttpUrl,
} from '@/plugin/pageBridge'
import { pluginPageSrc } from '@/plugin/pageUrl'
import { createPluginHttp } from '@/plugin/pluginHttp'
import { usePluginStore } from '@/plugin/store'

const props = defineProps<{
  /** Plugin that owns the page. */
  pluginId: string
  /** File inside the plugin `pages/` directory, as declared in the manifest. */
  file: string
}>()

const settings = useSettingsStore()
const pluginStore = usePluginStore()
const pluginHttp = createPluginHttp(props.pluginId)

const frame = useTemplateRef<HTMLIFrameElement>('frame')

// Relative on purpose: the whole app is served under the same prefix, so this
// keeps working behind a reverse proxy that mounts Nginx UI on a sub path.
const src = computed(() => pluginPageSrc(props.pluginId, props.file))

const theme = computed(() => (settings.theme === 'dark'
  ? 'dark'
  : 'light'))

let warnedAboutToken = false

/**
 * Posts to the page with target `*`: the sandbox gives the page an opaque
 * origin, so there is no address to target. The source check in handleMessage
 * keeps the bridge to this frame only.
 */
function postToPage(frameWindow: Window, message: unknown) {
  frameWindow.postMessage(message, '*')
}

/**
 * Forwards one nginx-ui:http message to the plugin's own HTTP endpoints. The
 * reply carries plain response fields only, never the axios error, because its
 * config holds the Authorization header.
 */
async function handleHttpRequest(frameWindow: Window, data: unknown) {
  const request = parsePageHttpRequest(data)
  if (!request) {
    // A refused path or method must still settle the page's promise. Invalid
    // ids and non-http messages have no addressee and are ignored.
    const rejection = buildPageHttpRejection(data)
    if (rejection)
      postToPage(frameWindow, rejection)
    return
  }

  const requestId = request.id

  function fail(error: string, status?: number, responseData?: unknown) {
    postToPage(frameWindow, {
      type: PAGE_HTTP_MESSAGE,
      id: requestId,
      ok: false,
      status,
      data: responseData,
      error,
    })
  }

  if (pluginStore.loaded[props.pluginId] !== 'loaded') {
    fail('The plugin is not loaded.')
    return
  }

  const url = resolvePluginHttpUrl(props.pluginId, request.path, window.location.href)
  if (!url) {
    fail('The path is outside the plugin HTTP endpoints.')
    return
  }

  const pluginBaseUrl = resolvePluginHttpUrl(props.pluginId, '/', window.location.href) ?? ''

  try {
    const response = await pluginHttp.request({
      method: request.method,
      url,
      data: request.body,
    })

    // If the browser followed a redirect, the final URL must stay under the
    // plugin's own HTTP prefix; never forward data from outside it.
    if (!isResponseFromPlugin(response, pluginBaseUrl)) {
      fail('The plugin redirected outside its HTTP endpoints.')
      return
    }

    postToPage(frameWindow, {
      type: PAGE_HTTP_MESSAGE,
      id: requestId,
      ok: true,
      status: response.status,
      data: response.data,
    })
  }
  catch (error) {
    const failedResponse = isAxiosError(error)
      ? error.response
      : undefined
    // A failed response can come from a followed redirect too: forwarding its
    // status or body would leak the REST API or another plugin's error content.
    if (!isResponseFromPlugin(failedResponse, pluginBaseUrl)) {
      fail('The plugin redirected outside its HTTP endpoints.')
      return
    }
    const message = error instanceof Error
      ? error.message
      : 'The request failed.'
    fail(message, failedResponse?.status, failedResponse?.data)
  }
}

/**
 * Bridge for zero-build pages, which run in a sandbox with an opaque origin
 * and cannot reach host storage, cookies or the REST API. A page asks for the
 * current theme or calls its plugin's HTTP endpoints, and the host answers on
 * the same channel. Messages from anything other than this iframe are ignored.
 */
function handleMessage(event: MessageEvent) {
  const frameWindow = frame.value?.contentWindow
  if (!frameWindow || event.source !== frameWindow)
    return

  const type = (event.data as { type?: string } | null)?.type

  // The token channel is gone: a sandboxed page must never hold a session
  // token, and the HTTP bridge below authenticates requests on its behalf.
  if (type === 'nginx-ui:token') {
    if (!warnedAboutToken) {
      console.warn('[plugin] the nginx-ui:token message is no longer supported, use nginx-ui:http instead')
      warnedAboutToken = true
    }
    return
  }

  if (type === PAGE_THEME_MESSAGE) {
    postToPage(frameWindow, { type: PAGE_THEME_MESSAGE, theme: theme.value })
    return
  }

  if (type === PAGE_HTTP_MESSAGE)
    void handleHttpRequest(frameWindow, event.data)
}

useEventListener(window, 'message', handleMessage)

// Push theme changes without waiting for the page to ask again.
watch(theme, value => {
  const frameWindow = frame.value?.contentWindow
  if (frameWindow)
    postToPage(frameWindow, { type: PAGE_THEME_MESSAGE, theme: value })
})
</script>

<template>
  <ACard :styles="{ body: { padding: 0 } }">
    <iframe
      ref="frame"
      class="plugin-iframe"
      sandbox="allow-scripts"
      :src="src"
      :title="props.pluginId"
    />
  </ACard>
</template>

<style lang="less" scoped>
.plugin-iframe {
  display: block;
  width: 100%;
  height: calc(100vh - 260px);
  min-height: 420px;
  border: none;
}

@media (max-width: 512px) {
  .plugin-iframe {
    height: calc(100vh - 220px);
  }
}
</style>
