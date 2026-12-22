import type { BasicAuthChange, BasicAuthFile, BasicAuthServerState } from '@/api/basic_auth'
import { useDebounceFn } from '@vueuse/core'
import basicAuth from '@/api/basic_auth'
import { useNgxConfigStore } from '@/components/NgxConfigEditor'
import { patchNgxConfig } from '@/components/NgxConfigEditor/patchConfig'
import { useReadOnly } from '@/composables/useReadOnly'

// Password protection of the site open in the editor. Like the access lists,
// the backend detects and rewrites the directives for basic and advanced mode.
export const useBasicAuthStore = defineStore('basicAuth', () => {
  const { isReadOnly } = useReadOnly()
  const { ngxConfig, configText } = storeToRefs(useNgxConfigStore())

  const active = ref(false)
  const advanced = ref(false)
  const servers = ref<BasicAuthServerState[]>([])
  const files = ref<BasicAuthFile[]>([])
  const isApplying = ref(false)

  function source() {
    return advanced.value
      ? { content: configText.value }
      : { config: ngxConfig.value }
  }

  // Each request takes a ticket; only the newest may write, so a slow state
  // request cannot overwrite the result of an apply.
  let seq = 0

  async function refresh() {
    // Parsing the submitted configuration is refused to read-only users.
    if (!active.value || isReadOnly.value)
      return
    const ticket = ++seq
    let next: BasicAuthServerState[] = []
    try {
      next = (await basicAuth.getState(source())).servers ?? []
    }
    catch {
      // The content does not parse at the moment; the access control card and
      // the editor already say so.
    }
    if (ticket === seq)
      servers.value = next
  }

  const scheduleRefresh = useDebounceFn(refresh, 400)
  watch(
    () => advanced.value ? configText.value : ngxConfig.value,
    () => scheduleRefresh(),
    { deep: true },
  )
  watch(advanced, () => refresh())

  async function apply(change: BasicAuthChange) {
    isApplying.value = true
    const ticket = ++seq
    try {
      const result = await basicAuth.apply(source(), [change])
      if (!advanced.value)
        patchNgxConfig(ngxConfig.value, result.config)
      else if (result.content !== undefined)
        configText.value = result.content
      if (ticket === seq)
        servers.value = result.servers ?? []
    }
    finally {
      isApplying.value = false
    }
  }

  function fileName(slug?: string) {
    return files.value.find(f => f.slug === slug)?.name ?? slug ?? ''
  }

  function activate() {
    active.value = true
    basicAuth.getAll().then(({ data }) => {
      files.value = data ?? []
    })
    refresh()
  }

  function deactivate() {
    active.value = false
    seq++
    servers.value = []
  }

  return {
    advanced,
    servers,
    files,
    isApplying,
    refresh,
    apply,
    fileName,
    activate,
    deactivate,
  }
})
