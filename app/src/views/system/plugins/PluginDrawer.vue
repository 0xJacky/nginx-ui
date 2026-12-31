<script setup lang="ts">
import type { PluginDrawerTab } from './presets'
import type { PluginInfo } from '@/api/plugin'
import type { PluginUpdateInfo } from '@/api/plugin_marketplace'
import { ArrowUpOutlined } from '@antdv-next/icons'
import { PluginIcon } from '@nginxui/plugin-market-ui'
import { useWindowSize } from '@vueuse/core'
import { localizedPluginName } from '@/api/plugin'
import { useReadOnly } from '@/composables/useReadOnly'
import gettext from '@/gettext'
import { localizeRemovedMessage } from '@/lib/helper/removedMessage'
import LogsPanel from './LogsPanel.vue'
import PluginOverview from './PluginOverview.vue'
import { isToggleDisabled, statusOf } from './presets'
import SettingsPanel from './SettingsPanel.vue'
import TrustTag from './TrustTag.vue'

const props = defineProps<{
  plugin?: PluginInfo
  update?: PluginUpdateInfo
  hasNodes: boolean
  toggling?: boolean
}>()

const emit = defineEmits<{
  toggle: [checked: boolean]
  sync: []
  uninstall: []
  update: []
  updateDetails: []
  updated: []
}>()

const { isReadOnly } = useReadOnly()

const open = defineModel<boolean>('open', { default: false })
const tab = defineModel<PluginDrawerTab>('tab', { default: 'overview' })

const { width: windowWidth } = useWindowSize()
// A phone gets the whole screen instead of an unusable sliver.
const drawerSize = computed(() => Math.min(760, windowWidth.value))

const name = computed(() => (props.plugin
  ? localizedPluginName(props.plugin, gettext.current)
  : ''))
const status = computed(() => (props.plugin
  ? statusOf(props.plugin)
  : undefined))
const toggleDisabled = computed(() => (props.plugin
  ? isToggleDisabled(props.plugin)
  : true))

const tabs = computed(() => [
  {
    key: 'overview',
    label: $gettext('Overview'),
  },
  {
    key: 'settings',
    label: $gettext('Settings'),
  },
  // Only an administrator may read what a plugin wrote.
  ...isReadOnly.value
    ? []
    : [
        {
          key: 'logs',
          label: $gettext('Logs'),
        },
      ],
])

const isActive = (key: PluginDrawerTab) => open.value && tab.value === key
</script>

<template>
  <ADrawer
    v-model:open="open"
    :size="drawerSize"
    placement="right"
    class="plugin-drawer"
  >
    <template #title>
      <div v-if="props.plugin" class="drawer-title">
        <PluginIcon
          :src="props.plugin.icon_url"
          :name="name"
          :size="36"
          :muted="!props.plugin.enabled"
        />
        <div class="min-w-0">
          <div class="flex items-center gap-2">
            <span class="truncate font-semibold">{{ name }}</span>
            <span class="drawer-version">v{{ props.plugin.version }}</span>
            <button
              v-if="props.update"
              type="button"
              class="drawer-update"
              @click="emit('updateDetails')"
            >
              <ArrowUpOutlined />
              <span>v{{ props.update.latest_version }}</span>
            </button>
            <TrustTag :plugin="props.plugin" />
          </div>
          <div class="drawer-id truncate">
            {{ props.plugin.id }}
          </div>
        </div>
      </div>
    </template>

    <template #extra>
      <div v-if="props.plugin && status" class="flex items-center gap-3">
        <ATooltip :title="localizeRemovedMessage(props.plugin.last_error) || status.hint?.() || undefined">
          <ABadge :status="status.badge" :text="status.label()" />
        </ATooltip>
        <ASwitch
          :checked="props.plugin.enabled"
          :disabled="isReadOnly || toggleDisabled"
          :loading="props.toggling"
          @change="checked => emit('toggle', Boolean(checked))"
        />
      </div>
    </template>

    <ATabs v-model:active-key="tab" :items="tabs">
      <template #contentRender="{ item }">
        <PluginOverview
          v-if="item.key === 'overview' && props.plugin"
          :plugin="props.plugin"
          :update="props.update"
          :has-nodes="props.hasNodes"
          @sync="emit('sync')"
          @uninstall="emit('uninstall')"
          @update="emit('update')"
          @update-details="emit('updateDetails')"
          @updated="emit('updated')"
        />

        <SettingsPanel
          v-else-if="item.key === 'settings'"
          :plugin="props.plugin"
          :active="isActive('settings')"
        />
        <LogsPanel
          v-else-if="item.key === 'logs'"
          :plugin="props.plugin"
          :active="isActive('logs')"
        />
      </template>
    </ATabs>
  </ADrawer>
</template>

<style lang="less" scoped>
.drawer-title {
  display: flex;
  align-items: center;
  gap: 12px;
  min-width: 0;
}

.drawer-version {
  flex: none;
  padding: 0 7px;
  font-size: 12px;
  font-weight: 400;
  line-height: 18px;
  color: var(--ant-color-text-secondary);
  background: var(--ant-color-fill-tertiary);
  border-radius: 999px;
}

.drawer-update {
  display: inline-flex;
  flex: none;
  align-items: center;
  gap: 3px;
  padding: 0 7px;
  font-family: inherit;
  font-size: 12px;
  font-variant-numeric: tabular-nums;
  font-weight: 600;
  line-height: 18px;
  color: var(--ant-color-primary);
  background: var(--ant-color-primary-bg);
  border: 1px solid var(--ant-color-primary-border);
  border-radius: 999px;
  cursor: pointer;

  &:hover {
    background: var(--ant-color-primary-bg-hover);
  }
}

.drawer-id {
  font-family: ui-monospace, SFMono-Regular, Menlo, Consolas, monospace;
  font-size: 12px;
  font-weight: 400;
  color: var(--ant-color-text-quaternary);
}
</style>
