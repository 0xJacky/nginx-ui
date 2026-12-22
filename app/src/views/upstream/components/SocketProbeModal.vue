<script setup lang="ts">
import type { ProbeKindInfo } from '@/api/site_navigation'
import type { SocketInfo } from '@/api/upstream'
import upstream from '@/api/upstream'
import PluginConfigForm from '@/components/PluginConfigForm'
import { createProbeKindOptions } from '@/plugin/probeKind'

const props = defineProps<{
  socket?: SocketInfo
  probeKinds: ProbeKindInfo[]
}>()

const emit = defineEmits<{
  saved: []
}>()

const { message } = useGlobalApp()
const visible = defineModel<boolean>('open', { required: true })

const DEFAULT_INTERVAL = 60
const DEFAULT_TIMEOUT = 5

const kind = ref('')
const config = ref<Record<string, string>>({})
const interval = ref(DEFAULT_INTERVAL)
const timeout = ref(DEFAULT_TIMEOUT)
const isLoaded = ref(false)
const isSaving = ref(false)

const options = computed(() => createProbeKindOptions(props.probeKinds, kind.value, $gettext('Built-in TCP / TLS connect')))
const selectedKind = computed(() => props.probeKinds.find(item => item.kind === kind.value))

watch(visible, async (open, _, onCleanup) => {
  if (!open || !props.socket)
    return
  let isCancelled = false
  onCleanup(() => {
    isCancelled = true
  })
  isLoaded.value = false
  try {
    const stored = await upstream.getSocketConfig(props.socket.socket)
    if (isCancelled)
      return
    kind.value = stored.probe_kind ?? ''
    config.value = { ...stored.probe_config }
    interval.value = stored.probe_interval || DEFAULT_INTERVAL
    timeout.value = stored.probe_timeout || DEFAULT_TIMEOUT
    isLoaded.value = true
  }
  catch (error) {
    console.error('Failed to load the check of the server:', error)
  }
})

function handleKindChange() {
  config.value = {}
}

async function save() {
  if (!props.socket)
    return
  isSaving.value = true
  try {
    await upstream.updateSocketConfig(props.socket.socket, {
      enabled: props.socket.enabled,
      probe: {
        kind: kind.value,
        config: config.value,
        interval: interval.value,
        timeout: timeout.value,
      },
    })
    message.success($gettext('Saved successfully'))
    visible.value = false
    emit('saved')
  }
  catch (error) {
    // The HTTP layer already shows the reason.
    console.error('Failed to save the check of the server:', error)
  }
  finally {
    isSaving.value = false
  }
}
</script>

<template>
  <AModal
    v-model:open="visible"
    :title="`${$gettext('Check Method')} - ${socket?.socket ?? ''}`"
    :confirm-loading="isSaving"
    :ok-button-props="{ disabled: !isLoaded }"
    :ok-text="$gettext('Save')"
    @ok="save"
  >
    <AAlert
      class="mb-4"
      type="info"
      show-icon
      :title="$gettext('The check only reports the status. Nginx keeps sending traffic to the server, and its configuration is not changed.')"
    />
    <AForm layout="vertical">
      <AFormItem :label="$gettext('Check Method')">
        <ASelect
          v-model:value="kind"
          data-testid="upstream-probe-kind"
          :options="options"
          @change="handleKindChange"
        />
      </AFormItem>
      <template v-if="kind">
        <AAlert
          v-if="!selectedKind"
          class="mb-4"
          type="warning"
          show-icon
          :title="$gettext('The plugin that provides this check is not enabled. The check fails until it is enabled again or another check method is selected.')"
        />
        <PluginConfigForm
          v-else
          v-model="config"
          :fields="selectedKind.fields"
        />
        <div class="grid grid-cols-1 sm:grid-cols-2 gap-x-4">
          <AFormItem :label="$gettext('Check Interval (seconds)')">
            <AInputNumber v-model:value="interval" class="w-full" :min="10" :max="3600" :precision="0" />
          </AFormItem>
          <AFormItem :label="$gettext('Timeout (seconds)')">
            <AInputNumber v-model:value="timeout" class="w-full" :min="1" :max="60" :precision="0" />
          </AFormItem>
        </div>
      </template>
    </AForm>
  </AModal>
</template>
