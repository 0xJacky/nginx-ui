<script setup lang="ts">
import type { MonitorTarget } from '@/api/site_navigation'
import { siteNavigationApi } from '@/api/site_navigation'
import { isMonitorURL } from '../siteMonitor'
import SiteMonitorFields from './SiteMonitorFields.vue'

interface Emits {
  (e: 'created'): void
}

const emit = defineEmits<Emits>()
const { message } = useGlobalApp()

const visible = defineModel<boolean>('open', { required: true })
const target = ref<MonitorTarget>({ name: '', url: '' })
const saving = ref(false)

watch(visible, open => {
  if (open)
    target.value = { name: '', url: '' }
})

async function create() {
  saving.value = true
  try {
    await siteNavigationApi.createMonitor(target.value)
    message.success($gettext('Monitor added'))
    emit('created')
    visible.value = false
  }
  catch (error) {
    // The HTTP layer already shows the reason.
    console.error('Failed to add monitor:', error)
  }
  finally {
    saving.value = false
  }
}
</script>

<template>
  <AModal
    v-model:open="visible"
    :title="$gettext('Add Monitor')"
    :confirm-loading="saving"
    :ok-button-props="{ disabled: !isMonitorURL(target.url) }"
    @ok="create"
  >
    <p class="text-gray-600 dark:text-gray-400">
      {{ $gettext('Watch a URL that this Nginx UI does not serve. Alerts and check settings can be changed on its card.') }}
    </p>
    <AForm layout="vertical">
      <SiteMonitorFields v-model="target" />
    </AForm>
  </AModal>
</template>
