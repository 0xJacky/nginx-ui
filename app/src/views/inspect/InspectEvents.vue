<script setup lang="ts">
import type { TableSorterResult } from 'antdv-next'
import type { InspectColumn, TableSort } from './composables/useInspectTable'
import type { InspectEventRow, InspectEventSort, InspectEventSortColumn, InspectLive, InspectLiveMessage, InspectStatus, Severity } from '@/api/inspect'
import dayjs from 'dayjs'
import inspect from '@/api/inspect'
import { bytesToSize } from '@/lib/helper'
import { useWebSocket } from '@/lib/websocket'
import ColumnSettings from './components/ColumnSettings.vue'
import CopyValue from './components/CopyValue.vue'
import EventDrawer from './components/EventDrawer.vue'
import ExportButton from './components/ExportButton.vue'
import InspectFilterBar from './components/InspectFilterBar.vue'
import InspectStatusAlert from './components/InspectStatusAlert.vue'
import SelectionBar from './components/SelectionBar.vue'
import SeverityTag from './components/SeverityTag.vue'
import StatusTag from './components/StatusTag.vue'
import { actsOnItsOwn, useCopySelection } from './composables/useCopySelection'
import { useInspectFilter } from './composables/useInspectFilter'
import { inspectTableClass, useInspectTable } from './composables/useInspectTable'
import { useTimeFormat } from './composables/useTimeFormat'
import { formatMs, originLabel, statusDescription, statusLabel } from './labels'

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
  received: number
  userAgent: string
  upstream: string
  severity: number | Severity | ''
  score: number
  rules: string
  /** The request as the server sent it, for "Copy as JSON". */
  source: InspectEventRow | InspectLive
}

const MAX_LIVE_ROWS = 500

/** The server column each sortable table column sorts by. */
const SORT_COLUMNS: Record<string, InspectEventSortColumn> = {
  ts: 'ts',
  client: 'client',
  country: 'country',
  host: 'host',
  path: 'path',
  status: 'status',
  statusText: 'status',
  durationMs: 'duration_ms',
  bytes: 'bytes_sent',
  received: 'bytes_received',
  severity: 'severity',
}

const route = useRoute()
const router = useRouter()
const { filter, fields, range, timeWindow, setWindow, active, setRange, setField, reset, refresh } = useInspectFilter()
const { timeFormat, formatTime, fullTime } = useTimeFormat()

const status = ref<InspectStatus | null>(null)
const rows = ref<InspectEventRow[]>([])
const next = ref(0)
const nextOffset = ref(0)
const isLoading = ref(false)
const isLive = ref(false)
const liveRows = ref<Row[]>([])
const skipped = ref(0)
const selectedId = ref<number | null>(null)
const selectedLive = ref<InspectLive | null>(null)
const isDrawerOpen = ref(false)

/** The sort of the stored requests, kept in the route query; null is newest first. */
const sort = computed<TableSort | null>(() => {
  const key = String(route.query.sort ?? '')
  if (!(key in SORT_COLUMNS))
    return null
  return { key, desc: route.query.order !== 'asc' }
})

/** The sort as the server names its column, for an export in table order. */
const exportSort = computed<InspectEventSort | null>(() => sort.value
  ? { column: SORT_COLUMNS[sort.value.key], desc: sort.value.desc }
  : null)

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
    received: e.bytes_received,
    userAgent: e.user_agent,
    upstream: e.upstream,
    severity: e.severity,
    score: e.score,
    rules: e.rules,
    source: e,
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
    received: e.request_length ?? e.bytes_received ?? 0,
    userAgent: e.user_agent ?? '',
    upstream: e.upstream_addr ?? '',
    severity,
    score: l.score,
    rules: (l.findings ?? []).map(f => f.rule).join(','),
    source: l,
  }
}

const tableRows = computed<Row[]>(() => isLive.value
  ? liveRows.value
  : rows.value.map(fromStored))

/** The rows ticked for "Copy as JSON". */
const { selectedKeys, rowSelection, clear: clearSelection, copySelected } = useCopySelection(
  tableRows,
  r => r.key,
  r => r.source,
  [filter, sort, isLive],
)

async function load(more = false) {
  isLoading.value = true
  try {
    if (!more)
      status.value = await inspect.getStatus()
    if (!status.value?.running)
      return
    const s = sort.value
    const page = s
      ? await inspect.getSortedEvents(filter.value, { column: SORT_COLUMNS[s.key], desc: s.desc }, more
          ? nextOffset.value
          : 0)
      : await inspect.getEvents(filter.value, more
          ? next.value
          : undefined)
    rows.value = more
      ? [
          ...rows.value,
          ...(page.events ?? []),
        ]
      : (page.events ?? [])
    next.value = s
      ? 0
      : page.next
    nextOffset.value = page.next_offset ?? 0
  }
  catch {
    // The request layer shows the error.
  }
  finally {
    isLoading.value = false
  }
}

const hasMore = computed(() => !isLive.value && (sort.value
  ? nextOffset.value > 0
  : next.value > 0))

watch([filter, sort], () => {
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

const columnDefs = computed<InspectColumn<Row>[]>(() => [
  {
    title: $gettext('Time'),
    key: 'ts',
    width: timeFormat.value === 'time' || timeFormat.value === 'relative'
      ? 120
      : 200,
  },
  {
    title: $gettext('Client'),
    key: 'client',
    width: 150,
    ellipsis: true,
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
    width: 320,
    ellipsis: true,
  },
  {
    title: $gettext('Status'),
    key: 'status',
    width: 110,
  },
  {
    title: $gettext('Description'),
    key: 'statusText',
    width: 180,
    ellipsis: true,
  },
  {
    title: $gettext('Duration'),
    key: 'durationMs',
    width: 150,
    align: 'right',
  },
  {
    title: $gettext('Sent'),
    key: 'bytes',
    width: 130,
    align: 'right',
  },
  {
    title: $gettext('Received'),
    key: 'received',
    width: 130,
    align: 'right',
  },
  {
    title: $gettext('User Agent'),
    key: 'userAgent',
    width: 260,
    ellipsis: true,
    hidden: true,
  },
  {
    title: $gettext('Upstream'),
    key: 'upstream',
    width: 170,
    ellipsis: true,
    hidden: true,
  },
  {
    title: $gettext('Finding'),
    key: 'severity',
    width: 160,
  },
].map(c => ({
  ...c,
  align: c.align as InspectColumn['align'],
  // The stored requests sort on the server; the live ones arrive in order.
  sortable: !isLive.value && c.key in SORT_COLUMNS,
})))

const table = useInspectTable<Row>('events', columnDefs, () => isLive.value
  ? null
  : sort.value)

function onTableChange(_p: unknown, _f: unknown, sorter: TableSorterResult<Row> | TableSorterResult<Row>[]) {
  const s = Array.isArray(sorter)
    ? sorter[0]
    : sorter
  const key = String(s?.columnKey ?? '')
  const query = { ...route.query }
  if (s?.order && key in SORT_COLUMNS) {
    query.sort = key
    query.order = s.order === 'ascend'
      ? 'asc'
      : 'desc'
  }
  else {
    delete query.sort
    delete query.order
  }
  router.replace({ query })
}

function rowProps(row: Row) {
  return {
    onClick: (event: MouseEvent) => {
      if (!actsOnItsOwn(event.target))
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
        :time-window="timeWindow"
        :active="active"
        :fields="fields"
        :loading="isLoading"
        :hide-range="isLive"
        @update:range="setRange"
        @set="setField"
        @reset="reset"
        @clear-window="setWindow(null)"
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
        <div class="flex-1" />
        <SelectionBar :count="selectedKeys.length" @copy="copySelected" @clear="clearSelection" />
        <ExportButton v-if="!isLive" kind="events" :filter="filter" :sort="exportSort" />
        <ColumnSettings
          :choices="table.choices.value"
          @visible="table.setVisible"
          @move="table.move"
          @reset="table.reset"
        />
      </AFlex>

      <ATable
        :class="inspectTableClass"
        size="small"
        :columns="table.columns.value"
        :data-source="tableRows"
        :loading="isLoading && !isLive"
        :pagination="false"
        :scroll="{ x: table.scrollX.value }"
        :on-row="rowProps"
        :row-selection="rowSelection"
        row-class-name="cursor-pointer"
        row-key="key"
        @change="onTableChange"
        @resize-column="table.onResize"
      >
        <template #bodyCell="{ column, record }">
          <template v-if="column.key === 'ts'">
            <ATooltip :title="fullTime(record.ts)">
              <CopyValue :value="fullTime(record.ts)">
                <span class="tabular-nums">{{ formatTime(record.ts) }}</span>
              </CopyValue>
            </ATooltip>
          </template>
          <template v-else-if="column.key === 'client'">
            <CopyValue :value="record.client">
              <span class="tabular-nums">{{ record.client }}</span>
            </CopyValue>
          </template>
          <template v-else-if="column.key === 'country'">
            {{ originLabel(record.country, record.client) }}
          </template>
          <template v-else-if="column.key === 'host'">
            <CopyValue :value="record.host" />
          </template>
          <template v-else-if="column.key === 'path'">
            <CopyValue :value="record.path">
              <span class="mr-1 font-semibold">{{ record.method }}</span>
              <span>{{ record.path }}</span>
              <span v-if="record.hasQuery" class="text-gray-500 dark:text-gray-400">?…</span>
            </CopyValue>
          </template>
          <template v-else-if="column.key === 'status'">
            <button
              v-if="record.status"
              type="button"
              class="cell-drill"
              :title="$gettext('Filter by %{value}', { value: String(record.status) })"
              @click="setField('status', String(record.status))"
            >
              <StatusTag :status="record.status" bare />
            </button>
          </template>
          <template v-else-if="column.key === 'statusText'">
            <ATooltip v-if="record.status" :title="statusLabel(record.status)">
              <button
                type="button"
                class="cell-drill truncate"
                @click="setField('status', String(record.status))"
              >
                {{ statusDescription(record.status) }}
              </button>
            </ATooltip>
          </template>
          <template v-else-if="column.key === 'durationMs'">
            <span class="tabular-nums">{{ formatMs(record.durationMs) }}</span>
          </template>
          <template v-else-if="column.key === 'bytes'">
            <span class="tabular-nums">{{ bytesToSize(record.bytes) }}</span>
          </template>
          <template v-else-if="column.key === 'received'">
            <span class="tabular-nums">{{ bytesToSize(record.received) }}</span>
          </template>
          <template v-else-if="column.key === 'userAgent'">
            <CopyValue :value="record.userAgent" />
          </template>
          <template v-else-if="column.key === 'upstream'">
            <CopyValue :value="record.upstream" />
          </template>
          <template v-else-if="column.key === 'severity'">
            <ATooltip v-if="record.rules" :title="record.rules">
              <SeverityTag :severity="record.severity" />
            </ATooltip>
          </template>
        </template>
      </ATable>

      <div v-if="hasMore" class="mt-4 text-center">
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

<style scoped>
/* A cell value that filters by itself, without opening the request. */
.cell-drill {
  display: inline-block;
  max-width: 100%;
  padding: 0;
  border: 0;
  background: transparent;
  color: inherit;
  font: inherit;
  text-align: left;
  cursor: pointer;
}

.cell-drill:hover,
.cell-drill:focus-visible {
  text-decoration: underline dotted;
  text-underline-offset: 3px;
}
</style>
