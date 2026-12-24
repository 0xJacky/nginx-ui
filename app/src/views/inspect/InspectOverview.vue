<script setup lang="ts">
import type { InspectDimension, InspectOverview, InspectPoint, InspectStatus } from '@/api/inspect'
import { UnorderedListOutlined } from '@antdv-next/icons'
import inspect from '@/api/inspect'
import { bytesToSize } from '@/lib/helper'
import InspectFilterBar from './components/InspectFilterBar.vue'
import InspectStatusAlert from './components/InspectStatusAlert.vue'
import SeverityTag from './components/SeverityTag.vue'
import TimeChart from './components/TimeChart.vue'
import TopTable from './components/TopTable.vue'
import { useInspectFilter } from './composables/useInspectFilter'
import { formatCount, formatMs, formatPercent, SEVERITIES } from './labels'

const { filter, fields, range, active, setRange, setField, drill, reset, refresh, query } = useInspectFilter()

const status = ref<InspectStatus | null>(null)
const overview = ref<InspectOverview | null>(null)
const points = ref<InspectPoint[]>([])
const isLoading = ref(false)
const reloadKey = ref(0)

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

async function load() {
  isLoading.value = true
  try {
    status.value = await inspect.getStatus()
    if (!status.value.running)
      return
    const [o, t] = await Promise.all([
      inspect.getOverview(filter.value),
      inspect.getTimeseries(filter.value),
    ])
    overview.value = o
    points.value = t.points ?? []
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

const tiles = computed(() => {
  const o = overview.value
  if (!o)
    return []
  return [
    {
      key: 'requests',
      title: $gettext('Requests'),
      value: formatCount(o.requests),
    },
    {
      key: 'errors',
      title: $gettext('5xx Rate'),
      value: formatPercent(o.error_rate),
    },
    {
      key: 'p95',
      title: $gettext('p95 Latency'),
      value: formatMs(o.p95_ms),
    },
    {
      key: 'p50',
      title: $gettext('Median Latency'),
      value: formatMs(o.p50_ms),
    },
    {
      key: 'clients',
      title: $gettext('Clients'),
      value: formatCount(o.clients),
    },
    {
      key: 'traffic',
      title: $gettext('Sent'),
      value: bytesToSize(o.bytes_sent),
    },
  ]
})

const severityCounts = computed(() => SEVERITIES
  .slice()
  .reverse()
  .map(s => ({ severity: s, count: overview.value?.findings_by_severity?.[s] ?? 0 }))
  .filter(s => s.count > 0))
</script>

<template>
  <div>
    <InspectStatusAlert :status="status" />

    <ACard size="small" class="mb-4">
      <InspectFilterBar
        :range="range"
        :active="active"
        :fields="fields"
        :loading="isLoading"
        @update:range="setRange"
        @set="setField"
        @reset="reset"
        @refresh="reload"
      />
      <AFlex wrap gap="small" align="center" class="text-sm">
        <RouterLink :to="{ path: '/intelligence/events', query }">
          <AButton size="small">
            <template #icon>
              <UnorderedListOutlined />
            </template>
            {{ $gettext('Show these requests') }}
          </AButton>
        </RouterLink>
        <RouterLink :to="{ path: '/intelligence/findings', query }">
          <AButton size="small">
            {{ $gettext('Show these findings') }}
          </AButton>
        </RouterLink>
        <span v-if="overview?.sampled" class="text-gray-500 dark:text-gray-400">
          {{ $gettext('Counted from stored requests, which are sampled: the figures are lower than the traffic.') }}
        </span>
      </AFlex>
    </ACard>

    <template v-if="status?.running">
      <ARow :gutter="[16, 16]" class="mb-4">
        <ACol v-for="tile in tiles" :key="tile.key" :xs="12" :sm="8" :lg="4">
          <ACard size="small" class="h-full">
            <AStatistic :title="tile.title" :value="tile.value" />
          </ACard>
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
          <TimeChart kind="traffic" :title="$gettext('Requests by Status')" :points="points" :loading="isLoading" />
        </ACol>
        <ACol :xs="24" :xl="12">
          <TimeChart kind="latency" :title="$gettext('Latency')" :points="points" :loading="isLoading" />
        </ACol>
        <ACol :xs="24">
          <TimeChart kind="findings" :title="$gettext('Findings over Time')" :points="points" :loading="isLoading" />
        </ACol>
      </ARow>

      <ARow :gutter="[16, 16]">
        <ACol v-for="dimension in PANELS" :key="dimension" :xs="24" :md="12" :xl="8">
          <TopTable :dimension="dimension" :filter="filter" :reload-key="reloadKey" @drill="onDrill" />
        </ACol>
      </ARow>
    </template>
  </div>
</template>
