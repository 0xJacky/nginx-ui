<script setup lang="ts">
import type { LocationQueryRaw } from 'vue-router'
import type { DataMode } from './components/DataChart.vue'
import type { InspectDimension, InspectOverview, InspectPoint, InspectStatus } from '@/api/inspect'
import { UnorderedListOutlined } from '@antdv-next/icons'
import inspect from '@/api/inspect'
import { useReadOnly } from '@/composables/useReadOnly'
import { bytesToSize } from '@/lib/helper'
import AdminFilterAlert from './components/AdminFilterAlert.vue'
import DataChart from './components/DataChart.vue'
import EventDrawer from './components/EventDrawer.vue'
import InspectFilterBar from './components/InspectFilterBar.vue'
import InspectStatusAlert from './components/InspectStatusAlert.vue'
import LargestRequests from './components/LargestRequests.vue'
import SeverityTag from './components/SeverityTag.vue'
import TimeChart from './components/TimeChart.vue'
import TopTable from './components/TopTable.vue'
import { transfersQuery, useInspectFilter } from './composables/useInspectFilter'
import { formatCount, formatMs, formatPercent, SEVERITIES } from './labels'
import { needsAdmin, offeredFields } from './where'

const { filter, fields, range, timeWindow, setWindow, active, setRange, setField, drill, reset, refresh, query } = useInspectFilter()

const router = useRouter()
/** Read-only users see the sums, not single requests or findings. */
const { isReadOnly } = useReadOnly()

const status = ref<InspectStatus | null>(null)
const overview = ref<InspectOverview | null>(null)
const points = ref<InspectPoint[]>([])
const isLoading = ref(false)
const reloadKey = ref(0)
/** Seconds per chart bucket, to drill into the one clicked. */
const bucket = ref(60)
const selectedId = ref<number | null>(null)
const isDrawerOpen = ref(false)

const PANELS: InspectDimension[] = [
  'host',
  'path',
  'client',
  'country',
  'status',
  'rule',
  'user_agent',
  'upstream',
  'method',
  'category',
  'tls_protocol',
  'server_port',
]

/** The panels the server answers for this user. */
const panels = computed(() => offeredFields(PANELS, isReadOnly.value))
/** A link an administrator shared can hold a filter a read-only user may not use. */
const isRefused = computed(() => isReadOnly.value && needsAdmin(filter.value))

async function load() {
  isLoading.value = true
  try {
    status.value = await inspect.getStatus()
    if (!status.value.running || isRefused.value)
      return
    const [o, t] = await Promise.all([
      inspect.getOverview(filter.value),
      inspect.getTimeseries(filter.value),
    ])
    overview.value = o
    points.value = t.points ?? []
    bucket.value = t.bucket || 60
  }
  catch {
    // The request layer shows the error.
  }
  finally {
    isLoading.value = false
  }
}

watch(filter, load, { immediate: true, deep: true })

function reload() {
  refresh()
  reloadKey.value++
}

function onDrill(dimension: InspectDimension, value: string) {
  drill(dimension, value)
}

/** What a click on a summary card does: narrow the filter or open a list. */
type TileAction
  = | { field: 'status', value: string }
    | { path: string, query?: LocationQueryRaw }

interface Tile {
  key: string
  title: string
  value: string
  /** A second figure under the value. */
  detail?: string
  hint: string
  action: TileAction
}

function ratio(part: number, whole: number) {
  return whole > 0
    ? part / whole
    : 0
}

const tiles = computed<Tile[]>(() => {
  const o = overview.value
  if (!o)
    return []
  const events = '/intelligence/events'
  return [
    {
      key: 'requests',
      title: $gettext('Requests'),
      value: formatCount(o.requests),
      hint: $gettext('Show these requests'),
      action: { path: events },
    },
    {
      key: 'ok',
      title: $gettext('2xx Rate'),
      value: formatPercent(ratio(o.status_2xx, o.requests)),
      hint: $gettext('Filter by 2xx'),
      action: { field: 'status', value: '2xx' },
    },
    {
      key: 'denied',
      title: $gettext('4xx Rate'),
      value: formatPercent(ratio(o.status_4xx, o.requests)),
      hint: $gettext('Filter by 4xx'),
      action: { field: 'status', value: '4xx' },
    },
    {
      key: 'errors',
      title: $gettext('5xx Rate'),
      value: formatPercent(o.error_rate),
      hint: $gettext('Filter by 5xx'),
      action: { field: 'status', value: '5xx' },
    },
    {
      key: 'clients',
      title: $gettext('Clients'),
      value: formatCount(o.clients),
      hint: $gettext('Show the clients'),
      action: { path: '/intelligence/clients' },
    },
    {
      key: 'sent',
      title: $gettext('Sent'),
      value: bytesToSize(o.bytes_sent),
      detail: $gettext('%{size} completed', {
        size: bytesToSize(o.completed_sent ?? 0),
      }),
      hint: $gettext('Largest responses first'),
      action: {
        path: events,
        query: { sort: 'bytes', order: 'desc' },
      },
    },
    {
      key: 'received',
      title: $gettext('Received'),
      value: bytesToSize(o.bytes_received),
      detail: $gettext('%{size} completed', {
        size: bytesToSize(o.completed_received ?? 0),
      }),
      hint: $gettext('Largest requests first, such as uploads'),
      action: {
        path: events,
        query: { sort: 'received', order: 'desc' },
      },
    },
    {
      key: 'p95',
      title: $gettext('p95 Latency'),
      value: formatMs(o.p95_ms),
      hint: $gettext('Slowest requests first'),
      action: {
        path: events,
        query: { sort: 'durationMs', order: 'desc' },
      },
    },
  ]
})

function openTile(tile: Tile) {
  const action = tile.action
  if ('field' in action) {
    setField(action.field, action.value)
    return
  }
  if (isReadOnly.value)
    return
  router.push({
    path: action.path,
    query: {
      ...query.value,
      ...action.query,
    },
  })
}

/**
 * Opens what a click in a chart points at: the requests of that bucket, of
 * the clicked status class, slowest first for the latency chart, or the
 * findings of that bucket.
 */
function onChartSelect(kind: 'traffic' | 'latency' | 'findings', time: number, series: string) {
  if (isReadOnly.value)
    return
  const from = Math.floor(time / 1000 / bucket.value) * bucket.value
  const drilled: LocationQueryRaw = { ...query.value, from, to: from + bucket.value }
  if (kind === 'findings') {
    router.push({ path: '/intelligence/findings', query: drilled })
    return
  }
  if (kind === 'latency') {
    router.push({
      path: '/intelligence/events',
      query: { ...drilled, sort: 'durationMs', order: 'desc' },
    })
    return
  }
  const status = series.startsWith('status_')
    ? series.slice('status_'.length)
    : undefined
  router.push({
    path: '/intelligence/events',
    query: { ...drilled, status: status ?? drilled.status },
  })
}

function onTransfersSelect(time: number, series: string, mode: DataMode) {
  if (isReadOnly.value)
    return
  router.push({
    path: '/intelligence/events',
    query: transfersQuery(query.value, filter.value, time, bucket.value, series, mode),
  })
}

function openEvent(id: number) {
  selectedId.value = id
  isDrawerOpen.value = true
}

const severityCounts = computed(() => SEVERITIES
  .slice()
  .reverse()
  .map(s => ({ severity: s, count: overview.value?.findings_by_severity?.[s] ?? 0 }))
  .filter(s => s.count > 0))
</script>

<template>
  <div class="overflow-x-clip">
    <InspectStatusAlert :status="status" show-losses />

    <ACard size="small" class="mb-4">
      <InspectFilterBar
        :range="range"
        :time-window="timeWindow"
        :active="active"
        :fields="fields"
        :loading="isLoading"
        @update:range="setRange"
        @set="setField"
        @reset="reset"
        @clear-window="setWindow(null)"
        @refresh="reload"
      />
      <AFlex wrap gap="small" align="center" class="text-sm">
        <RouterLink v-if="!isReadOnly" :to="{ path: '/intelligence/events', query }">
          <AButton size="small">
            <template #icon>
              <UnorderedListOutlined />
            </template>
            {{ $gettext('Show these requests') }}
          </AButton>
        </RouterLink>
        <RouterLink v-if="!isReadOnly" :to="{ path: '/intelligence/findings', query }">
          <AButton size="small">
            {{ $gettext('Show these findings') }}
          </AButton>
        </RouterLink>
        <span v-if="overview?.sampled" class="text-gray-500 dark:text-gray-400">
          {{ $gettext('Counted from stored requests, which are sampled: the figures are lower than the traffic.') }}
        </span>
      </AFlex>
    </ACard>

    <AdminFilterAlert v-if="isRefused" />

    <template v-else-if="status?.running">
      <ARow :gutter="[16, 16]" class="mb-4">
        <ACol v-for="tile in tiles" :key="tile.key" :xs="12" :sm="8" :lg="6" :xxl="3">
          <ATooltip :title="tile.hint">
            <ACard size="small" hoverable class="h-full cursor-pointer" role="button" tabindex="0" @click="openTile(tile)" @keydown.enter="openTile(tile)">
              <AStatistic :title="tile.title" :value="tile.value" />
              <div v-if="tile.detail" class="mt-1 text-xs text-gray-500 tabular-nums dark:text-gray-400">
                {{ tile.detail }}
              </div>
            </ACard>
          </ATooltip>
        </ACol>
      </ARow>

      <ACard size="small" class="mb-4" :title="$gettext('Findings')">
        <AFlex wrap gap="middle" align="center">
          <AStatistic :value="formatCount(overview?.findings)" />
          <button
            v-for="s in severityCounts"
            :key="s.severity"
            type="button"
            class="cursor-pointer border-0 bg-transparent p-0"
            :title="$gettext('Filter by severity')"
            @click="setField('min_severity', s.severity)"
          >
            <SeverityTag :severity="s.severity" />
            <span class="tabular-nums">{{ formatCount(s.count) }}</span>
          </button>
          <span v-if="!severityCounts.length" class="text-gray-500 dark:text-gray-400">
            {{ $gettext('Nothing suspicious in this range.') }}
          </span>
        </AFlex>
      </ACard>

      <ARow :gutter="[16, 16]" class="mb-4">
        <ACol :xs="24" :xl="12">
          <TimeChart kind="traffic" drillable :title="$gettext('Requests by Status')" :points="points" :loading="isLoading" @select="(t, s) => onChartSelect('traffic', t, s)" />
        </ACol>
        <ACol :xs="24" :xl="12">
          <TimeChart kind="latency" drillable :title="$gettext('Latency')" :points="points" :loading="isLoading" @select="(t, s) => onChartSelect('latency', t, s)" />
        </ACol>
        <ACol :xs="24" :xl="12">
          <DataChart :title="$gettext('Data Transferred')" :points="points" :loading="isLoading" @select="onTransfersSelect" />
        </ACol>
        <ACol :xs="24" :xl="12">
          <TimeChart kind="findings" drillable :title="$gettext('Findings over Time')" :points="points" :loading="isLoading" @select="(t, s) => onChartSelect('findings', t, s)" />
        </ACol>
      </ARow>

      <ARow :gutter="[16, 16]">
        <ACol v-for="dimension in panels" :key="dimension" :xs="24" :md="12" :xl="8">
          <TopTable :dimension="dimension" :filter="filter" :reload-key="reloadKey" @drill="onDrill" />
        </ACol>
        <ACol v-if="!isReadOnly" :xs="24" :md="12" :xl="8">
          <LargestRequests :filter="filter" :query="query" :reload-key="reloadKey" @open="openEvent" />
        </ACol>
      </ARow>
    </template>

    <EventDrawer v-model:open="isDrawerOpen" :event-id="selectedId" @filter="(key, value) => setField(key, value)" />
  </div>
</template>
