<script setup lang="ts">
import type { InspectEvent, InspectFinding, InspectFindingRow, InspectLive } from '@/api/inspect'
import { CopyOutlined, FilterOutlined, InfoCircleOutlined, SafetyCertificateOutlined, StopOutlined } from '@antdv-next/icons'
import { useClipboard, useWindowSize } from '@vueuse/core'
import dayjs from 'dayjs'
import inspect from '@/api/inspect'
import { bytesToSize } from '@/lib/helper'
import { categoryLabel, formatMs, originLabel } from '../labels'
import BlockModal from './BlockModal.vue'
import CopyValue from './CopyValue.vue'
import ExceptionModal from './ExceptionModal.vue'
import LongText from './LongText.vue'
import SeverityTag from './SeverityTag.vue'
import StatusTag from './StatusTag.vue'

const props = defineProps<{
  /** A stored event to load. */
  eventId?: number | null
  /** A live event, shown as it arrived. */
  live?: InspectLive | null
}>()

const emit = defineEmits<{
  filter: [key: 'client' | 'host' | 'path', value: string]
}>()

const open = defineModel<boolean>('open', { default: false })

const { width } = useWindowSize()
const size = computed(() => Math.min(820, width.value))
// legacy copies over plain HTTP too, where the Clipboard API is missing.
const { copy } = useClipboard({ legacy: true })
const { message } = useGlobalApp()

const event = ref<InspectEvent | null>(null)
const findings = ref<(InspectFinding | InspectFindingRow)[]>([])
const isLoading = ref(false)
const isNotStored = ref(false)
const isBlockOpen = ref(false)
const isExceptionOpen = ref(false)

watch([
  open,
  () => props.eventId,
  () => props.live,
], async () => {
  if (!open.value)
    return
  isNotStored.value = false
  if (props.live) {
    event.value = props.live.event
    findings.value = props.live.findings ?? []
    return
  }
  if (!props.eventId)
    return
  isLoading.value = true
  event.value = null
  findings.value = []
  try {
    const detail = await inspect.getEvent(props.eventId)
    event.value = detail.event
    findings.value = detail.findings ?? []
  }
  catch {
    isNotStored.value = true
  }
  finally {
    isLoading.value = false
  }
}, { immediate: true })

const title = computed(() => {
  const e = event.value
  if (!e)
    return $gettext('Request')
  if (e.kind === 'stream')
    return `${e.transport?.toUpperCase() ?? 'TCP'} ${e.server_addr}:${e.server_port}`
  return `${e.method ?? ''} ${e.uri ?? ''}`.trim()
})

const fullUrl = computed(() => {
  const e = event.value
  if (!e || e.kind !== 'http')
    return ''
  const query = e.query
    ? `?${e.query}`
    : ''
  return `${e.scheme ?? 'http'}://${e.host ?? e.server_name ?? ''}${e.uri ?? ''}${query}`
})

function headerRows(headers?: Record<string, string>) {
  return Object.entries(headers ?? {})
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([name, value]) => ({ name, value }))
}

const requestHeaders = computed(() => headerRows(event.value?.request_headers))
const responseHeaders = computed(() => headerRows(event.value?.response_headers))
const headerColumns = computed(() => [
  {
    title: $gettext('Name'),
    dataIndex: 'name',
    width: 200,
  },
  {
    title: $gettext('Value'),
    dataIndex: 'value',
  },
])

function severityOf(f: InspectFinding | InspectFindingRow) {
  return f.severity
}

function seconds(value?: number) {
  return value
    ? formatMs(value * 1000)
    : ''
}

async function copyJson() {
  await copy(JSON.stringify({ event: event.value, findings: findings.value }, null, 2))
  message.success($gettext('Copied'))
}

function filterBy(key: 'client' | 'host' | 'path', value?: string) {
  if (!value)
    return
  emit('filter', key, value)
  open.value = false
}
</script>

<template>
  <ADrawer v-model:open="open" :size="size" destroy-on-hidden :title="title">
    <template #extra>
      <ASpace>
        <AButton v-if="event" size="small" @click="copyJson">
          <template #icon>
            <CopyOutlined />
          </template>
          {{ $gettext('Copy as JSON') }}
        </AButton>
      </ASpace>
    </template>

    <ASpin :spinning="isLoading">
      <AResult
        v-if="isNotStored"
        status="info"
        :title="$gettext('This request is no longer stored')"
        :sub-title="$gettext('Requests are kept for the retention set in the preferences; their findings and summaries stay longer.')"
      />

      <template v-else-if="event">
        <AFlex wrap gap="small" align="center" class="mb-4">
          <StatusTag :status="event.status" />
          <span>{{ dayjs(event.time).format('YYYY-MM-DD HH:mm:ss.SSS') }}</span>
          <span>{{ formatMs(event.duration * 1000) }}</span>
          <span>{{ bytesToSize(event.bytes_sent) }}</span>
          <div class="flex-1" />
          <AButton size="small" @click="filterBy('client', event.remote_addr)">
            <template #icon>
              <FilterOutlined />
            </template>
            {{ $gettext('This client') }}
          </AButton>
          <AButton v-if="event.host" size="small" @click="filterBy('host', event.host)">
            <template #icon>
              <FilterOutlined />
            </template>
            {{ $gettext('This host') }}
          </AButton>
          <AButton size="small" :title="$gettext('Add this client to the exceptions, so that it is never blocked')" @click="isExceptionOpen = true">
            <template #icon>
              <SafetyCertificateOutlined />
            </template>
            {{ $gettext('Never block') }}
          </AButton>
          <AButton size="small" danger @click="isBlockOpen = true">
            <template #icon>
              <StopOutlined />
            </template>
            {{ $gettext('Block client') }}
          </AButton>
        </AFlex>

        <template v-if="findings.length">
          <ADivider title-placement="start" class="!mt-0">
            {{ $gettext('Findings') }}
          </ADivider>
          <div v-for="(f, i) in findings" :key="i" class="finding mb-3">
            <AFlex wrap gap="small" align="center">
              <SeverityTag :severity="severityOf(f)" />
              <strong>{{ f.title }}</strong>
              <span class="text-gray-500 dark:text-gray-400">{{ categoryLabel(f.category) }} · {{ f.rule }}</span>
            </AFlex>
            <div v-if="f.field || f.evidence" class="mt-1">
              <span v-if="f.field" class="mr-2 text-gray-500 dark:text-gray-400">{{ f.field }}</span>
              <code v-if="f.evidence" class="evidence">{{ f.evidence }}</code>
            </div>
          </div>
        </template>

        <ADivider title-placement="start">
          {{ event.kind === 'http' ? $gettext('Request') : $gettext('Session') }}
        </ADivider>
        <ADescriptions :column="{ xs: 1, md: 2 }" size="small" bordered>
          <ADescriptionsItem :label="$gettext('Client')">
            <CopyValue :value="event.remote_addr">
              {{ event.remote_addr }}:{{ event.remote_port }}
            </CopyValue>
          </ADescriptionsItem>
          <ADescriptionsItem :label="$gettext('Proxy Protocol')">
            <!-- Requests stored before the flag existed only carry the peer. -->
            {{ event.proxy_protocol || event.peer_addr ? $gettext('Used') : $gettext('Not used') }}
          </ADescriptionsItem>
          <ADescriptionsItem :label="$gettext('Country')">
            {{ originLabel(event.country, event.remote_addr) || $gettext('Unknown') }}
          </ADescriptionsItem>
          <ADescriptionsItem :label="$gettext('Server')">
            <CopyValue :value="`${event.server_addr}:${event.server_port}`" />
          </ADescriptionsItem>
          <template v-if="event.kind === 'http'">
            <ADescriptionsItem :label="$gettext('Server Name')">
              <CopyValue :value="event.server_name" />
            </ADescriptionsItem>
            <ADescriptionsItem :label="$gettext('URL')" :span="2">
              <CopyValue :value="fullUrl">
                <LongText :text="fullUrl" :max="200" />
              </CopyValue>
            </ADescriptionsItem>
            <ADescriptionsItem :label="$gettext('Protocol')">
              {{ event.protocol }}
            </ADescriptionsItem>
            <ADescriptionsItem :label="$gettext('Request Size')">
              {{ bytesToSize(event.request_length ?? 0) }}
            </ADescriptionsItem>
            <ADescriptionsItem v-if="event.user_agent" :label="$gettext('User Agent')" :span="2">
              <CopyValue :value="event.user_agent">
                <LongText :text="event.user_agent" />
              </CopyValue>
            </ADescriptionsItem>
            <ADescriptionsItem v-if="event.referer" :label="$gettext('Referer')" :span="2">
              <CopyValue :value="event.referer">
                <LongText :text="event.referer" />
              </CopyValue>
            </ADescriptionsItem>
            <ADescriptionsItem v-if="event.remote_user || event.auth_scheme" :label="$gettext('Authentication')">
              {{ [event.auth_scheme, event.remote_user].filter(Boolean).join(' · ') }}
            </ADescriptionsItem>
            <ADescriptionsItem v-if="event.request_id" :label="$gettext('Request ID')">
              <CopyValue :value="event.request_id">
                <code>{{ event.request_id }}</code>
              </CopyValue>
            </ADescriptionsItem>
            <ADescriptionsItem :label="$gettext('Connection')">
              #{{ event.connection }} · {{ $gettext('request %{n}', { n: String(event.connection_requests ?? 1) }) }}
            </ADescriptionsItem>
          </template>
          <template v-else>
            <ADescriptionsItem :label="$gettext('Transport')">
              {{ event.transport?.toUpperCase() }}
            </ADescriptionsItem>
            <ADescriptionsItem :label="$gettext('Received')">
              {{ bytesToSize(event.bytes_received ?? 0) }}
            </ADescriptionsItem>
            <ADescriptionsItem v-if="event.preread_sni" :label="$gettext('SNI (preread)')">
              <CopyValue :value="event.preread_sni" />
            </ADescriptionsItem>
            <ADescriptionsItem v-if="event.preread_alpn" :label="$gettext('ALPN (preread)')">
              {{ event.preread_alpn }}
            </ADescriptionsItem>
          </template>
        </ADescriptions>

        <template v-if="event.tls_protocol">
          <ADivider title-placement="start">
            TLS
          </ADivider>
          <ADescriptions :column="{ xs: 1, md: 2 }" size="small" bordered>
            <ADescriptionsItem :label="$gettext('Protocol')">
              {{ event.tls_protocol }}
            </ADescriptionsItem>
            <ADescriptionsItem :label="$gettext('Cipher')">
              {{ event.tls_cipher }}
            </ADescriptionsItem>
            <ADescriptionsItem v-if="event.tls_server_name" :label="$gettext('SNI')">
              <CopyValue :value="event.tls_server_name" />
            </ADescriptionsItem>
            <ADescriptionsItem v-if="event.tls_alpn" label="ALPN">
              {{ event.tls_alpn }}
            </ADescriptionsItem>
            <ADescriptionsItem :label="$gettext('Session Reused')">
              {{ event.tls_session_reused ? $gettext('Used') : $gettext('Not used') }}
            </ADescriptionsItem>
            <ADescriptionsItem v-if="event.tls_client_verify" :label="$gettext('Client Certificate')">
              {{ event.tls_client_verify }}
            </ADescriptionsItem>
          </ADescriptions>
        </template>

        <template v-if="event.upstream_addr">
          <ADivider title-placement="start">
            {{ $gettext('Upstream') }}
          </ADivider>
          <ADescriptions :column="{ xs: 1, md: 2 }" size="small" bordered>
            <ADescriptionsItem :label="$gettext('Address')">
              <CopyValue :value="event.upstream_addr" />
            </ADescriptionsItem>
            <ADescriptionsItem :label="$gettext('Status')">
              {{ event.upstream_status }}
            </ADescriptionsItem>
            <ADescriptionsItem v-if="event.upstream_connect_time" :label="$gettext('Connect')">
              {{ seconds(event.upstream_connect_time) }}
            </ADescriptionsItem>
            <ADescriptionsItem v-if="event.upstream_header_time" :label="$gettext('First Header')">
              {{ seconds(event.upstream_header_time) }}
            </ADescriptionsItem>
            <ADescriptionsItem v-if="event.upstream_first_byte_time" :label="$gettext('First Byte')">
              {{ seconds(event.upstream_first_byte_time) }}
            </ADescriptionsItem>
            <ADescriptionsItem v-if="event.upstream_response_time" :label="$gettext('Response')">
              {{ seconds(event.upstream_response_time) }}
            </ADescriptionsItem>
            <ADescriptionsItem v-if="event.upstream_cache_status" :label="$gettext('Cache')">
              {{ event.upstream_cache_status }}
            </ADescriptionsItem>
          </ADescriptions>
        </template>

        <template v-if="requestHeaders.length">
          <ADivider title-placement="start">
            {{ $gettext('Request Headers') }}
          </ADivider>
          <ATable size="small" :columns="headerColumns" :data-source="requestHeaders" :pagination="false" row-key="name">
            <template #bodyCell="{ column, record }">
              <CopyValue v-if="column.dataIndex === 'value'" :value="record.value">
                <LongText :text="record.value" />
              </CopyValue>
            </template>
          </ATable>
        </template>

        <template v-if="responseHeaders.length">
          <ADivider title-placement="start">
            {{ $gettext('Response Headers') }}
          </ADivider>
          <ATable size="small" :columns="headerColumns" :data-source="responseHeaders" :pagination="false" row-key="name">
            <template #bodyCell="{ column, record }">
              <CopyValue v-if="column.dataIndex === 'value'" :value="record.value">
                <LongText :text="record.value" />
              </CopyValue>
            </template>
          </ATable>
        </template>

        <template v-if="event.body">
          <ADivider title-placement="start">
            <CopyValue :value="event.body">
              {{ $gettext('Request Body') }}
            </CopyValue>
            <ATooltip v-if="event.body_truncated" :title="$gettext('Cut to the maximum body size. Findings cover the part shown.')">
              <ATag class="ml-2 cursor-help">
                {{ $gettext('Truncated') }} <InfoCircleOutlined />
              </ATag>
            </ATooltip>
          </ADivider>
          <pre class="body">{{ event.body }}</pre>
        </template>
        <div class="mt-4 text-xs text-gray-500 dark:text-gray-400">
          {{ $gettext('Credentials in headers, query strings and bodies are replaced before they are stored.') }}
        </div>
      </template>
    </ASpin>

    <ExceptionModal v-model:open="isExceptionOpen" :cidr="event?.remote_addr" />
    <BlockModal
      v-model:open="isBlockOpen"
      :cidr="event?.remote_addr"
      :reason="findings[0]?.title"
    />
  </ADrawer>
</template>

<style scoped>
.evidence,
.body {
  padding: 2px 6px;
  border-radius: 4px;
  background: rgba(0, 0, 0, 0.04);
  font-family: ui-monospace, SFMono-Regular, Menlo, monospace;
  font-size: 12px;
  word-break: break-all;
}

.body {
  max-height: 320px;
  overflow: auto;
  padding: 8px;
  white-space: pre-wrap;
}

.dark .evidence,
.dark .body {
  background: rgba(255, 255, 255, 0.08);
}
</style>
