<script setup lang="ts">
import type { InspectEventRow, InspectLive, InspectLiveMessage, InspectStatus, Severity } from '@/api/inspect'
import dayjs from 'dayjs'
import inspect from '@/api/inspect'
import { bytesToSize } from '@/lib/helper'
import { useWebSocket } from '@/lib/websocket'
import EventDrawer from './components/EventDrawer.vue'
import InspectFilterBar from './components/InspectFilterBar.vue'
import InspectStatusAlert from './components/InspectStatusAlert.vue'
import SeverityTag from './components/SeverityTag.vue'
import { useInspectFilter } from './composables/useInspectFilter'
import { countryLabel, formatMs, statusColor } from './labels'

/** A row of the table, stored or live. */
interface Row {
  key: string
  id?: number
  live?: InspectLive
  ts: number
  client: string
  country: string
  host: string
  method: string
  path: string
  hasQuery: boolean
  status: number
  durationMs: number
  bytes: number
  severity: number | Severity | ''
  score: number
  rules: string
}

const MAX_LIVE_ROWS = 500

const { filter, fields, range, active, setRange, setField, reset, refresh } = useInspectFilter()

const status = ref<InspectStatus | null>(null)
const rows = ref<InspectEventRow[]>([])
const next = ref(0)
const isLoading = ref(false)
const isLive = ref(false)
const liveRows = ref<Row[]>([])
const skipped = ref(0)
const selectedId = ref<number | null>(null)
const selectedLive = ref<InspectLive | null>(null)
const isDrawerOpen = ref(false)

function fromStored(e: InspectEventRow): Row {
  return {
    key: `s${e.id}`,
    id: e.id,
    ts: e.ts,
    client: e.client,
    country: e.country,
    host: e.host || e.sni,
    method: e.method || e.kind.toUpperCase(),
    path: e.path,
    hasQuery: e.has_query,
    status: e.status,
    durationMs: e.duration_ms,
    bytes: e.bytes_sent,
    severity: e.severity,
    score: e.score,
    rules: e.rules,
  }
}

let liveSeq = 0
function fromLive(l: InspectLive): Row {
  const e = l.event
  const worst = (l.findings ?? []).map(f => f.severity)
  const order = [
    'info',
    'low',
    'medium',
    'high',
    'critical',
  ]
  const severity: Severity | '' = worst.sort((a, b) => order.indexOf(b) - order.indexOf(a))[0] ?? ''
  return {
    key: `l${++liveSeq}`,
    live: l,
    ts: dayjs(e.time).valueOf(),
    client: e.remote_addr,
    country: e.country ?? '',
    host: e.host || e.server_name || e.preread_sni || '',
    method: e.method || e.kind.toUpperCase(),
    path: e.uri ?? `${e.server_addr}:${e.server_port}`,
    hasQuery: !!e.query,
    status: e.status,
    durationMs: Math.round(e.duration * 1000),
    bytes: e.bytes_sent,
    severity,
    score: l.score,
    rules: (l.findings ?? []).map(f => f.rule).join(','),
  }
}

const tableRows = computed<Row[]>(() => isLive.value
  ? liveRows.value
  : rows.value.map(fromStored))

async function load(more = false) {
  isLoading.value = true
  try {
    if (!more)
      status.value = await inspect.getStatus()
    if (!status.value?.running)
      return
    const page = await inspect.getEvents(filter.value, more
      ? next.value
      : undefined)
    rows.value = more
      ? [
          ...rows.value,
          ...(page.events ?? []),
        ]
      : (page.events ?? [])
    next.value = page.next
  }
  catch {
    // The request layer shows the error.
  }
  finally {
    isLoading.value = false
  }
}

watch(filter, () => {
  if (!isLive.value)
    load()
}, { immediate: true, deep: true })

// The live view takes the host, the client and "with findings" of the
// filter; the server applies them before sending.
let socket: ReturnType<typeof useWebSocket<string>> | null = null
const scope = effectScope()

function stopLive() {
  socket?.close()
  socket = null
}

function startLive() {
  stopLive()
  liveRows.value = []
  skipped.value = 0
  scope.run(() => {
    socket = useWebSocket<string>(inspect.liveWebSocketUrl, true, {
      onMessage: (_ws, message) => {
        try {
          const batch = JSON.parse(message.data) as InspectLiveMessage
          skipped.value += batch.skipped
          const incoming = batch.events.map(fromLive).reverse()
          liveRows.value = [
            ...incoming,
            ...liveRows.value,
          ].slice(0, MAX_LIVE_ROWS)
        }
        catch {
          // A message that is not a batch is ignored.
        }
      },
    }, {
      host: fields.value.host,
      client: fields.value.client,
      flagged: fields.value.flagged
        ? 'true'
        : undefined,
    })
  })
}

watch(isLive, live => {
  if (live) {
    startLive()
  }
  else {
    stopLive()
    load()
  }
})

watch(() => [fields.value.host, fields.value.client, fields.value.flagged], () => {
  if (isLive.value)
    startLive()
})

onBeforeUnmount(() => {
  stopLive()
  scope.stop()
})

function openRow(row: Row) {
  selectedId.value = row.id ?? null
  selectedLive.value = row.live ?? null
  isDrawerOpen.value = true
}

function reload() {
  if (isLive.value)
    startLive()
  else
    refresh()
}

const columns = computed(() => [
  {
    title: $gettext('Time'),
    key: 'ts',
    width: 110,
  },
  {
    title: $gettext('Client'),
    key: 'client',
    width: 150,
  },
  {
    title: $gettext('Country'),
    key: 'country',
    width: 170,
    ellipsis: true,
  },
  {
    title: $gettext('Host'),
    key: 'host',
    width: 180,
    ellipsis: true,
  },
  {
    title: $gettext('Request'),
    key: 'path',
    ellipsis: true,
  },
  {
    title: $gettext('Status'),
    key: 'status',
    width: 80,
  },
  {
    title: $gettext('Duration'),
    key: 'durationMs',
    width: 90,
    align: 'right' as const,
  },
  {
    title: $gettext('Size'),
    key: 'bytes',
    width: 90,
    align: 'right' as const,
  },
  {
    title: $gettext('Finding'),
    key: 'severity',
    width: 130,
  },
])

function rowProps(row: Row) {
  return {
    onClick: (event: MouseEvent) => {
      if (!(event.target as HTMLElement).closest('button, a'))
        openRow(row)
    },
  }
}
</script>

<template>
  <div>
    <InspectStatusAlert :status="status" />
    <ACard size="small">
      <InspectFilterBar
        :range="range"
        :active="active"
        :fields="fields"
        :loading="isLoading"
        :hide-range="isLive"
        @update:range="setRange"
        @set="setField"
        @reset="reset"
        @refresh="reload"
      />
      <AFlex align="center" gap="small" class="mb-3">
        <ASwitch v-model:checked="isLive" :disabled="!status?.running" />
        <span>{{ $gettext('Live') }}</span>
        <span v-if="isLive" class="text-xs text-gray-500 dark:text-gray-400">
          {{ $gettext('New requests appear at the top. Host, client and "with findings only" apply; other filters apply to stored requests.') }}
          <template v-if="skipped">
            {{ $gettext('%{n} not shown to keep up.', { n: String(skipped) }) }}
          </template>
        </span>
      </AFlex>

      <ATable
        size="small"
        :columns="columns"
        :data-source="tableRows"
        :loading="isLoading && !isLive"
        :pagination="false"
        :scroll="{ x: 1150 }"
        :on-row="rowProps"
        row-class-name="cursor-pointer"
        row-key="key"
      >
        <template #bodyCell="{ column, record }">
          <template v-if="column.key === 'ts'">
            <ATooltip :title="dayjs(record.ts).format('YYYY-MM-DD HH:mm:ss.SSS')">
              {{ dayjs(record.ts).format('HH:mm:ss') }}
            </ATooltip>
          </template>
          <template v-else-if="column.key === 'client'">
            <span class="tabular-nums">{{ record.client }}</span>
          </template>
          <template v-else-if="column.key === 'country'">
            {{ countryLabel(record.country) }}
          </template>
          <template v-else-if="column.key === 'host'">
            {{ record.host }}
          </template>
          <template v-else-if="column.key === 'path'">
            <span class="mr-1 font-semibold">{{ record.method }}</span>
            <span>{{ record.path }}</span>
            <span v-if="record.hasQuery" class="text-gray-500 dark:text-gray-400">?…</span>
          </template>
          <template v-else-if="column.key === 'status'">
            <ATag :color="statusColor(record.status)">
              {{ record.status }}
            </ATag>
          </template>
          <template v-else-if="column.key === 'durationMs'">
            <span class="tabular-nums">{{ formatMs(record.durationMs) }}</span>
          </template>
          <template v-else-if="column.key === 'bytes'">
            <span class="tabular-nums">{{ bytesToSize(record.bytes) }}</span>
          </template>
          <template v-else-if="column.key === 'severity'">
            <ATooltip v-if="record.rules" :title="record.rules">
              <SeverityTag :severity="record.severity" />
            </ATooltip>
          </template>
        </template>
      </ATable>

      <div v-if="!isLive && next" class="mt-4 text-center">
        <AButton :loading="isLoading" @click="load(true)">
          {{ $gettext('Load more') }}
        </AButton>
      </div>
    </ACard>

    <EventDrawer
      v-model:open="isDrawerOpen"
      :event-id="selectedId"
      :live="selectedLive"
      @filter="(key, value) => setField(key, value)"
    />
  </div>
</template>
