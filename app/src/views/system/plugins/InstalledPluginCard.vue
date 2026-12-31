<script setup lang="ts">
import type { MenuProps } from 'antdv-next'
import type { PluginDrawerTab } from './presets'
import type { PluginInfo } from '@/api/plugin'
import type { DelistedNotice, PluginUpdateInfo } from '@/api/plugin_marketplace'
import {
  ArrowUpOutlined,
  CloudSyncOutlined,
  DeleteOutlined,
  FileTextOutlined,
  GlobalOutlined,
  InfoCircleOutlined,
  MoreOutlined,
  SettingOutlined,
  WarningOutlined,
} from '@antdv-next/icons'
import { PluginIcon } from '@nginxui/plugin-market-ui'
import { localizedPluginDescription, localizedPluginName } from '@/api/plugin'
import { useReadOnly } from '@/composables/useReadOnly'
import gettext from '@/gettext'
import { localizeRemovedMessage } from '@/lib/helper/removedMessage'
import { webLink } from '@/lib/helper/webLink'
import { capabilityIcon, capabilityLabel } from './capabilities'
import { channelHint, channelLabel, pluginChannel } from './channel'
import { conflictNote } from './conflicts'
import { formatMemory, isBelowRecommended, memoryWarning, useSystemMemory } from './memory'
import { isToggleDisabled, needsAttention, statusOf } from './presets'
import SyncPolicyEditor from './SyncPolicyEditor.vue'
import TrustTag from './TrustTag.vue'
import { useConflictNames } from './useConflicts'

const props = defineProps<{
  plugin: PluginInfo
  hasNodes: boolean
  /** Newer release available from the configured marketplace catalogs. */
  update?: PluginUpdateInfo
  /** The catalog withdrew the installed version. */
  withdrawn?: boolean
  /** The catalogs took the plugin down. */
  delisted?: DelistedNotice
  toggling?: boolean
}>()

const emit = defineEmits<{
  open: [tab: PluginDrawerTab]
  toggle: [checked: boolean]
  sync: []
  uninstall: []
  update: []
  updateDetails: []
  updated: []
}>()

const { isReadOnly } = useReadOnly()

const name = computed(() => localizedPluginName(props.plugin, gettext.current))
const description = computed(() => localizedPluginDescription(props.plugin, gettext.current))
const homepage = computed(() => webLink(props.plugin.homepage_url))
const status = computed(() => statusOf(props.plugin))
const attention = computed(() => needsAttention(props.plugin, props.withdrawn))
const systemMb = useSystemMemory()
const lowMemory = computed(() => isBelowRecommended(props.plugin.recommended_memory_mb, systemMb.value))
const memoryHint = computed(() => lowMemory.value
  ? memoryWarning(props.plugin.recommended_memory_mb!, systemMb.value)
  : $gettext('Recommended memory: %{size}', {
      size: formatMemory(props.plugin.recommended_memory_mb ?? 0),
    }))
const conflictingNames = useConflictNames(() => props.plugin)
const channel = computed(() => pluginChannel(props.plugin))
const toggleDisabled = computed(() => isToggleDisabled(props.plugin))
const isMuted = computed(() => !props.plugin.enabled && !attention.value)
const updateTooltip = computed(() => {
  if (!props.update)
    return ''
  const version = `v${props.update.latest_version}`
  return props.update.permissions_changed
    ? $gettext('Update to %{version} (permissions changed)', { version })
    : $gettext('Update to %{version}', { version })
})

const toggleHint = computed(() => {
  if (toggleDisabled.value)
    return $gettext('This plugin cannot run on this node')
  return props.plugin.enabled
    ? $gettext('Disable')
    : $gettext('Enable')
})

const menuItems = computed<MenuProps['items']>(() => {
  const items: NonNullable<MenuProps['items']> = []

  if (props.hasNodes) {
    items.push({
      key: 'sync',
      label: $gettext('Sync to nodes'),
      icon: h(CloudSyncOutlined),
    })
  }
  if (homepage.value) {
    items.push({
      key: 'homepage',
      label: $gettext('Homepage'),
      icon: h(GlobalOutlined),
    })
  }

  // The destructive entry sits alone below a divider, unless it is the only one.
  if (items.length > 0)
    items.push({ type: 'divider' })
  items.push({
    key: 'uninstall',
    label: $gettext('Uninstall'),
    icon: h(DeleteOutlined),
    danger: true,
  })

  return items
})

function onMenuClick({ key }: { key: string | number }) {
  switch (key) {
    case 'sync':
      emit('sync')
      break
    case 'homepage':
      if (homepage.value)
        window.open(homepage.value, '_blank', 'noopener,noreferrer')
      break
    case 'uninstall':
      emit('uninstall')
      break
  }
}
</script>

<template>
  <article
    class="plugin-card is-clickable"
    :class="{
      'is-attention': attention,
      'is-error': attention && status.badge === 'error',
      'is-updatable': Boolean(update) && !attention,
      'is-muted': isMuted,
    }"
    role="button"
    tabindex="0"
    @click="emit('open', 'overview')"
    @keydown.enter.self="emit('open', 'overview')"
  >
    <div class="plugin-card-head">
      <PluginIcon :src="plugin.icon_url" :name="name" :size="40" :muted="isMuted" />
      <div class="plugin-card-body">
        <ATooltip :title="plugin.id" placement="topLeft">
          <span class="plugin-card-name">{{ name }}</span>
        </ATooltip>
        <div class="plugin-card-sub">
          <span class="plugin-card-version">v{{ plugin.version }}</span>
          <ATooltip v-if="update" :title="updateTooltip">
            <button
              type="button"
              class="plugin-card-update"
              @click.stop="emit('updateDetails')"
            >
              <ArrowUpOutlined />
              <span>v{{ update.latest_version }}</span>
            </button>
          </ATooltip>
          <ATooltip v-if="channel !== 'stable'" :title="channelHint(channel)">
            <span class="plugin-card-channel" :class="`is-${channel}`">{{ channelLabel(channel) }}</span>
          </ATooltip>
        </div>
      </div>
      <span class="flex-none" @click.stop>
        <ATooltip :title="toggleHint">
          <ASwitch
            :checked="plugin.enabled"
            :disabled="isReadOnly || toggleDisabled"
            :loading="toggling"
            @change="checked => emit('toggle', Boolean(checked))"
          />
        </ATooltip>
      </span>
    </div>

    <p class="plugin-card-description">
      {{ description || $gettext('No description provided.') }}
    </p>

    <div class="plugin-card-facts">
      <ATooltip :title="status.hint?.()">
        <span class="plugin-card-status" :class="`is-${status.badge}`">
          <ABadge :status="status.badge" />
          {{ status.label() }}
        </span>
      </ATooltip>
      <TrustTag :plugin="plugin" plain />
      <span
        v-for="capability in plugin.capabilities"
        :key="capability"
        class="plugin-card-fact"
      >
        <span :class="capabilityIcon(capability)" />
        {{ capabilityLabel(capability) }}
      </span>
      <ATooltip v-if="plugin.recommended_memory_mb" :title="memoryHint">
        <span class="plugin-card-fact" :class="{ 'is-warning': lowMemory }" :aria-label="memoryHint">
          <span class="i-tabler-cpu" />
          {{ formatMemory(plugin.recommended_memory_mb) }}
        </span>
      </ATooltip>
    </div>

    <div v-if="conflictingNames.length > 0" class="plugin-card-note">
      <InfoCircleOutlined class="plugin-card-note-icon flex-none" />
      <span class="min-w-0 break-words">{{ conflictNote(conflictingNames) }}</span>
    </div>

    <div v-if="delisted" :class="withdrawn ? 'plugin-card-error' : 'plugin-card-note'">
      <component :is="withdrawn ? WarningOutlined : InfoCircleOutlined" class="flex-none" :class="{ 'plugin-card-note-icon': !withdrawn }" />
      <span class="min-w-0 break-words">
        {{ withdrawn
          ? $gettext('This plugin was taken down from the catalog, and this version was withdrawn. Disable or uninstall it.')
          : $gettext('This plugin was taken down from the catalog and receives no more updates.') }}
        <template v-if="delisted.reason">{{ ' ' }}{{ $gettext('Reason: %{reason}', { reason: delisted.reason }) }}</template>
      </span>
    </div>
    <div v-else-if="withdrawn" class="plugin-card-error">
      <WarningOutlined class="flex-none" />
      <span class="min-w-0 break-words">{{ $gettext('The publisher withdrew this version. Update it, or disable it until a new version is available.') }}</span>
    </div>

    <div
      v-if="plugin.last_error"
      class="plugin-card-error"
      :title="localizeRemovedMessage(plugin.last_error)"
    >
      <WarningOutlined class="flex-none" />
      <span class="truncate">{{ localizeRemovedMessage(plugin.last_error) }}</span>
    </div>

    <div class="plugin-card-foot" @click.stop>
      <SyncPolicyEditor v-if="hasNodes" :plugin="plugin" compact @updated="emit('updated')" />
      <span v-else />

      <div class="plugin-card-actions">
        <ATooltip :title="$gettext('Settings')">
          <AButton type="text" size="small" :aria-label="$gettext('Settings')" @click="emit('open', 'settings')">
            <template #icon>
              <SettingOutlined />
            </template>
          </AButton>
        </ATooltip>
        <ATooltip v-if="!isReadOnly" :title="$gettext('Logs')">
          <AButton type="text" size="small" :aria-label="$gettext('Logs')" @click="emit('open', 'logs')">
            <template #icon>
              <FileTextOutlined />
            </template>
          </AButton>
        </ATooltip>
        <ADropdown
          :trigger="['click']"
          placement="bottomRight"
          :menu="{ items: menuItems, onClick: onMenuClick }"
        >
          <AButton type="text" size="small" :aria-label="$gettext('More actions')">
            <template #icon>
              <MoreOutlined />
            </template>
          </AButton>
        </ADropdown>
        <AButton
          v-if="update"
          type="primary"
          size="small"
          class="ml-1"
          @click="emit('update')"
        >
          <template #icon>
            <ArrowUpOutlined />
          </template>
          {{ $gettext('Update') }}
        </AButton>
      </div>
    </div>
  </article>
</template>

<style lang="less" scoped>
@import './plugin-card.less';

.plugin-card-update {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  padding: 0 7px;
  font-family: inherit;
  font-size: 11px;
  font-variant-numeric: tabular-nums;
  font-weight: 600;
  line-height: 18px;
  color: var(--ant-color-primary);
  background: var(--ant-color-primary-bg);
  border: 1px solid var(--ant-color-primary-border);
  border-radius: 999px;
  cursor: pointer;
  transition: background-color 0.2s ease;

  &:hover {
    background: var(--ant-color-primary-bg-hover);
  }

  &:focus-visible {
    outline: 2px solid var(--ant-color-primary);
    outline-offset: 1px;
  }
}

.plugin-card-error {
  display: flex;
  align-items: center;
  gap: 6px;
  min-width: 0;
  padding: 6px 10px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--ant-color-error);
  background: var(--ant-color-error-bg);
  border-radius: var(--ant-border-radius);
}

.plugin-card-note {
  display: flex;
  align-items: flex-start;
  gap: 6px;
  min-width: 0;
  padding: 6px 10px;
  font-size: 12px;
  line-height: 1.5;
  color: var(--ant-color-text-secondary);
  background: var(--ant-color-fill-quaternary);
  border-radius: var(--ant-border-radius);
}

// Keeps the icon on the first line when the names wrap.
.plugin-card-note-icon {
  margin-top: 3px;
}

.plugin-card-actions {
  display: flex;
  align-items: center;
  gap: 2px;
  margin-left: auto;
}
</style>
