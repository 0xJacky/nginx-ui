<script setup lang="ts">
import {
  CloseOutlined,
  PlusOutlined,
  ReloadOutlined,
  SaveOutlined,
  SettingOutlined,
} from '@antdv-next/icons'
import { useReadOnly } from '@/composables/useReadOnly'

defineProps<Props>()

defineEmits<Emits>()

const { isReadOnly } = useReadOnly()

interface Props {
  isConnected: boolean
  healthCheckEnabled: boolean
  refreshing: boolean
  settingsMode: boolean
  hasSites: boolean
}

interface Emits {
  (e: 'refresh'): void
  (e: 'toggleSettings'): void
  (e: 'saveOrder'): void
  (e: 'bulkAlerts'): void
  (e: 'cancelSettings'): void
  (e: 'addMonitor'): void
}
</script>

<template>
  <div class="site-navigation-header">
    <div class="flex flex-wrap items-center gap-4">
      <div class="flex items-center gap-2">
        <div
          class="w-3 h-3 rounded-full"
          :class="[isConnected ? 'bg-green-500' : 'bg-red-500']"
        />
        <span class="text-sm text-gray-600 dark:text-gray-400">
          {{ isConnected ? $gettext('Connected') : $gettext('Disconnected') }}
        </span>
      </div>

      <ATag
        v-if="!healthCheckEnabled"
        data-testid="site-health-check-global-paused"
        color="warning"
        variant="filled"
      >
        {{ $gettext('Health checks paused') }}
      </ATag>

      <div class="flex flex-wrap gap-2">
        <AButton
          v-if="settingsMode"
          :disabled="isReadOnly || !hasSites"
          @click="$emit('bulkAlerts')"
        >
          {{ $gettext('Failure notifications for all sites') }}
        </AButton>

        <AButton
          v-if="!isReadOnly"
          data-testid="add-site-monitor"
          @click="$emit('addMonitor')"
        >
          <template #icon>
            <PlusOutlined />
          </template>
          {{ $gettext('Add Monitor') }}
        </AButton>

        <AButton
          v-if="settingsMode"
          type="primary"
          @click="$emit('saveOrder')"
        >
          <template #icon>
            <SaveOutlined />
          </template>
          {{ $gettext('Save Order') }}
        </AButton>

        <AButton
          v-if="settingsMode"
          @click="$emit('cancelSettings')"
        >
          <template #icon>
            <CloseOutlined />
          </template>
        </AButton>

        <AButton
          v-if="!settingsMode"
          type="primary"
          :loading="refreshing"
          @click="$emit('refresh')"
        >
          <template #icon>
            <ReloadOutlined />
          </template>
        </AButton>

        <AButton
          v-if="!settingsMode"
          @click="$emit('toggleSettings')"
        >
          <template #icon>
            <SettingOutlined />
          </template>
        </AButton>
      </div>
    </div>
  </div>
</template>

<style scoped>
.site-navigation-header {
  @apply flex items-center justify-end;
}

/* Responsive design */
@media (max-width: 768px) {
  .site-navigation-header {
    @apply flex-col items-start gap-4;
  }
}
</style>
