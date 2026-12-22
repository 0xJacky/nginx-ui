<script setup lang="ts">
import type { SiteInfo } from '@/api/site_navigation'
import {
  ClockCircleOutlined,
  CodeOutlined,
  ExclamationCircleOutlined,
  SafetyCertificateOutlined,
  SettingOutlined,
} from '@antdv-next/icons'
import { truncate, upperFirst } from 'lodash'
import { SiteError, SiteStatus } from '@/constants/site-status'

interface Props {
  site: SiteInfo
  settingsMode: boolean
}

interface Emits {
  (e: 'openConfig', site: SiteInfo): void
}

defineProps<Props>()
defineEmits<Emits>()

// Check if site can be opened (only HTTP/HTTPS)
function canOpenSite(site: SiteInfo): boolean {
  const scheme = site.scheme || site.health_check_protocol || 'http'
  return scheme === 'http' || scheme === 'https'
}

// Open site in new tab (only for HTTP/HTTPS)
function openSite(site: SiteInfo) {
  if (!canOpenSite(site)) {
    return
  }

  // Prefer user-configured click URL from health check config.
  let targetUrl = site.health_check_config?.click_url || site.display_url || site.url

  // If we have scheme and host_port, construct the URL
  if (!site.health_check_config?.click_url && site.scheme && site.host_port && (site.scheme === 'http' || site.scheme === 'https')) {
    targetUrl = `${site.scheme}://${site.host_port}`
  }

  window.open(targetUrl, '_blank')
}

// Handle favicon loading error
function handleFaviconError(event: Event) {
  const img = event.target as HTMLImageElement
  img.style.display = 'none'
}

// Get avatar color based on site name
function getAvatarColor(name: string): string {
  const colors = [
    '#f87171',
    '#fb923c',
    '#facc15',
    '#a3e635',
    '#4ade80',
    '#22d3ee',
    '#60a5fa',
    '#a78bfa',
    '#f472b6',
    '#fb7185',
  ]

  let hash = 0
  for (let i = 0; i < name.length; i++) {
    hash = name.charCodeAt(i) + ((hash << 5) - hash)
  }

  return colors[Math.abs(hash) % colors.length]
}

// Get initials from site name
function getInitials(name: string): string {
  const parts = name.split('.')
  return truncate(
    parts
      .map(part => upperFirst(part.charAt(0)))
      .join(''),
    { length: 2, omission: '' },
  )
}

// Turn the backend error category into a short, readable reason. The raw
// error stays available as the tooltip, so operators can tell "nothing is
// listening" apart from "the certificate is not trusted" at a glance.
function getErrorSummary(site: SiteInfo): string {
  switch (site.error_type) {
    case SiteError.TLS:
      return $gettext('TLS certificate not trusted')
    case SiteError.DNS:
      return $gettext('Hostname could not be resolved')
    case SiteError.CONNECTION_REFUSED:
      return $gettext('Connection refused')
    case SiteError.TIMEOUT:
      return $gettext('Connection timed out')
    case SiteError.NETWORK:
      return $gettext('Network unreachable')
    case SiteError.REQUEST:
      return $gettext('Invalid health check request')
    default:
      return site.error ?? ''
  }
}

// Get status CSS class
function getStatusClass(status: string): string {
  switch (status) {
    case SiteStatus.ONLINE:
      return 'status-online'
    case SiteStatus.OFFLINE:
      return 'status-offline'
    case SiteStatus.ERROR:
      return 'status-error'
    case SiteStatus.CHECKING:
      return 'status-checking'
    default:
      return 'status-unknown'
  }
}

function formatCertRemaining(site: SiteInfo): string {
  if (site.cert_days_remaining === undefined)
    return ''

  if (site.cert_days_remaining < 0)
    return $gettext('Expired')

  return $gettext('%{days}d', {
    days: String(site.cert_days_remaining),
  })
}

function getSiteTitle(site: SiteInfo): string {
  const baseName = site.site_name || site.name
  if (Number.isFinite(site.index) && site.index > 0)
    return `${baseName} [${site.index}]`

  return baseName
}
</script>

<template>
  <div
    class="site-card"
    :class="{
      'settings-mode': settingsMode,
      'clickable': !settingsMode && canOpenSite(site),
      'non-clickable': !settingsMode && !canOpenSite(site),
    }"
    :data-url="site.url"
    @click="!settingsMode && canOpenSite(site) && openSite(site)"
  >
    <div class="site-card-header">
      <div class="site-main">
        <div class="site-icon">
          <img
            v-if="site.favicon_data"
            :src="site.favicon_data"
            :alt="site.name"
            class="w-8 h-8 rounded"
            @error="handleFaviconError"
          >
          <div
            v-else
            class="avatar-fallback"
            :style="{ backgroundColor: getAvatarColor(site.name) }"
          >
            {{ getInitials(site.name) }}
          </div>
        </div>

        <div class="site-info">
          <h3 class="site-title">
            {{ getSiteTitle(site) }}
          </h3>
          <ATag v-if="site.external" variant="filled" data-testid="site-monitor-tag">
            {{ $gettext('Monitor') }}
          </ATag>
        </div>
      </div>

      <div v-if="!settingsMode" class="site-status">
        <ATag
          v-if="!site.health_check_enabled"
          data-testid="site-health-check-disabled"
          color="default"
          variant="filled"
        >
          {{ $gettext('Disabled') }}
        </ATag>
        <ATag
          v-else-if="!site.effective_health_check_enabled"
          data-testid="site-health-check-paused"
          color="warning"
          variant="filled"
        >
          {{ $gettext('Paused') }}
        </ATag>
        <div
          v-else
          data-testid="site-health-check-status"
          class="status-indicator"
          :class="getStatusClass(site.status)"
        />
      </div>
    </div>

    <p class="site-url">
      <span v-if="site.scheme && site.host_port" class="url-parts">
        <span class="scheme">{{ site.scheme }}://</span><span class="host-port">{{ site.host_port }}</span>
      </span>
      <span v-else>{{ site.display_url || site.url }}</span>
    </p>

    <div class="site-details">
      <div v-if="site.status === SiteStatus.ONLINE" class="detail-item">
        <ClockCircleOutlined class="detail-icon" />
        <span>{{ site.response_time }}ms</span>
      </div>
      <div v-if="site.status_code" class="detail-item">
        <CodeOutlined class="detail-icon" />
        <span>{{ site.status_code }}</span>
      </div>
      <div
        v-if="site.cert_days_remaining !== undefined"
        class="detail-item"
        :class="{ error: site.cert_days_remaining < 0 }"
      >
        <SafetyCertificateOutlined class="detail-icon" />
        <span>{{ formatCertRemaining(site) }}</span>
      </div>
      <ATooltip v-if="site.error" :title="site.error">
        <div class="detail-item error" data-testid="site-health-check-error">
          <ExclamationCircleOutlined class="detail-icon" />
          <span>{{ getErrorSummary(site) }}</span>
        </div>
      </ATooltip>
    </div>

    <!-- Settings button in settings mode -->
    <div v-if="settingsMode" class="site-card-config">
      <AButton
        type="text"
        size="small"
        @click.stop="$emit('openConfig', site)"
      >
        <template #icon>
          <SettingOutlined />
        </template>
      </AButton>
    </div>

    <!-- Drag handle in settings mode -->
    <div v-if="settingsMode" class="drag-handle">
      <div class="drag-dots">
        <div class="dot" />
        <div class="dot" />
        <div class="dot" />
        <div class="dot" />
      </div>
    </div>
  </div>
</template>

<style scoped>
.site-card {
  @apply relative bg-white dark:bg-trueGray-900 rounded-lg shadow-sm border border-gray-200 dark:border-gray-700 p-4 transition-all duration-200;
}

.site-card.clickable {
  @apply cursor-pointer;
}

.site-card.non-clickable {
  @apply cursor-default;
  opacity: 0.8;
}

.site-card.settings-mode {
  @apply cursor-move;
}

.site-card-header {
  @apply flex items-start justify-between gap-3 mb-3;
}

.site-main {
  @apply flex items-center gap-3 min-w-0 flex-1;
}

.site-icon img {
  @apply w-8 h-8 rounded object-cover;
}

.avatar-fallback {
  @apply w-8 h-8 rounded flex items-center justify-center text-white font-medium text-sm;
}

.site-status {
  @apply flex items-center;
}

.status-indicator {
  @apply w-3 h-3 rounded-full;
}

.status-online {
  @apply bg-green-500;
}

.status-offline {
  @apply bg-red-500;
}

.status-error {
  @apply bg-yellow-500;
}

.status-checking {
  @apply bg-blue-500 animate-pulse;
}

.status-unknown {
  @apply bg-gray-400;
}

.site-info {
  @apply min-w-0 flex-1;
}

.site-title {
  @apply min-w-0 mb-0 font-medium text-gray-900 dark:text-gray-100 text-lg truncate;
}

.scheme {
  @apply text-sm text-gray-600 dark:text-gray-400;
}

.site-url {
  @apply mb-2 text-sm text-gray-600 dark:text-gray-400 truncate;
}

.url-parts {
  @apply inline;
}

.host-port {
  @apply text-gray-700 dark:text-gray-300;
}

.site-details {
  @apply flex flex-wrap gap-3 text-xs;
}

.detail-item {
  @apply flex items-center gap-1 text-gray-600 dark:text-gray-400;
}

.detail-item.error {
  @apply text-red-600 dark:text-red-400;
}

.detail-icon {
  @apply w-3 h-3;
}

.site-card-config {
  @apply absolute top-3 right-3 opacity-50;
}

.drag-handle {
  @apply absolute bottom-3 right-3 opacity-50 hover:opacity-100 transition-opacity;
}

.drag-dots {
  @apply grid grid-cols-2 gap-1 p-1;
}

.dot {
  @apply w-1 h-1 bg-gray-400 rounded-full;
}

/* Sortable states */
.site-card-ghost {
  @apply opacity-50;
}

.site-card-chosen {
  @apply transform scale-105;
}

.site-card-drag {
  @apply transform rotate-2;
}
</style>
