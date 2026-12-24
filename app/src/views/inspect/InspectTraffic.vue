<script setup lang="ts">
import type { LocationQueryRaw } from 'vue-router'
import type { PieSlice } from './chartOptions'
import type { InspectDimension, InspectOverview, InspectPoint, InspectStatus, InspectTopBy } from '@/api/inspect'
import { storeToRefs } from 'pinia'
import inspect from '@/api/inspect'
import { useSettingsStore } from '@/pinia'
import { statusClassColors } from './chartOptions'
import InspectFilterBar from './components/InspectFilterBar.vue'
import InspectStatusAlert from './components/InspectStatusAlert.vue'
import PieChart from './components/PieChart.vue'
import SeriesChart from './components/SeriesChart.vue'
import TimeChart from './components/TimeChart.vue'
import TopPie from './components/TopPie.vue'
import TopTable from './components/TopTable.vue'
import { useInspectFilter } from './composables/useInspectFilter'
import { countryLabel } from './labels'

const router = useRouter()
const { filter, fields, range, timeWindow, setWindow, active, setRange, setField, drill, reset, refresh, query } = useInspectFilter()
const { theme } = storeToRefs(useSettingsStore())

const status = ref<InspectStatus | null>(null)
const overview = ref<InspectOverview | null>(null)
const points = ref<InspectPoint[]>([])
const bucket = ref(60)
const isLoading = ref(false)
const reloadKey = ref(0)
/** Ranks the busiest lists by requests or by bytes both ways. */
const rankBy = ref<InspectTopBy>('requests')
const siteMetric = ref<'requests' | 'bytes'>('bytes')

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

const rankOptions = computed(() => [
  {
    label: $gettext('Requests'),
    value: 'requests',
  },
  {
    label: $gettext('Traffic'),
    value: 'bytes',
  },
])

const BUSIEST: { dimension: InspectDimension, title: () => string }[] = [
  {
    dimension: 'host',
    title: () => $gettext('Busiest Sites'),
  },
  {
    dimension: 'client',
    title: () => $gettext('Busiest Clients'),
  },
  {
    dimension: 'path',
    title: () => $gettext('Busiest Routes'),
  },
  {
    dimension: 'upstream',
    title: () => $gettext('Busiest Upstreams'),
  },
  {
    dimension: 'country',
    title: () => $gettext('Busiest Countries'),
  },
  {
    dimension: 'user_agent',
    title: () => $gettext('Busiest User Agents'),
  },
]

const statusSlices = computed<PieSlice[]>(() => {
  const o = overview.value
  if (!o)
    return []
  const colors = statusClassColors(theme.value === 'dark')
  return [
    {
      key: '2xx',
      label: '2xx',
      value: o.status_2xx,
      color: colors[0],
    },
    {
      key: '3xx',
      label: '3xx',
      value: o.status_3xx,
      color: colors[1],
    },
    {
      key: '4xx',
      label: '4xx',
      value: o.status_4xx,
      color: colors[2],
    },
    {
      key: '5xx',
      label: '5xx',
      value: o.status_5xx,
      color: colors[3],
    },
  ].filter(s => s.value > 0)
})

/** Opens the requests of one bucket of a chart, of one value when given. */
function openBucket(time: number, extra: LocationQueryRaw) {
  const from = Math.floor(time / 1000 / bucket.value) * bucket.value
  router.push({
    path: '/intelligence/events',
    query: {
      ...query.value,
      from,
      to: from + bucket.value,
      ...extra,
    },
  })
}

function onBandwidthSelect(time: number, series: string) {
  openBucket(time, {
    sort: series === 'bytes_received'
      ? 'received'
      : 'bytes',
    order: 'desc',
  })
}

function onSiteSelect(time: number, host: string, seconds: number) {
  const from = Math.floor(time / 1000 / seconds) * seconds
  router.push({
    path: '/intelligence/events',
    query: {
      ...query.value,
      host,
      from,
      to: from + seconds,
    },
  })
}
</script>

<template>
  <div>
    <InspectStatusAlert :status="status" />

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
        <span class="text-gray-500 dark:text-gray-400">{{ $gettext('Rank the busiest by') }}</span>
        <ASegmented v-model:value="rankBy" :options="rankOptions" size="small" />
        <span v-if="overview?.sampled" class="text-gray-500 dark:text-gray-400">
          {{ $gettext('Lists and pies count stored requests, which are sampled; traffic over time and per site count every request.') }}
        </span>
      </AFlex>
    </ACard>

    <template v-if="status?.running">
      <ARow :gutter="[16, 16]" class="mb-4">
        <ACol :xs="24" :xl="12">
          <TimeChart
            kind="bandwidth"
            drillable
            :title="$gettext('Traffic')"
            :points="points"
            :loading="isLoading"
            @select="onBandwidthSelect"
          />
        </ACol>
        <ACol :xs="24" :xl="12">
          <SeriesChart
            :title="siteMetric === 'bytes' ? $gettext('Traffic per Site') : $gettext('Requests per Site')"
            dimension="host"
            :metric="siteMetric"
            :filter="filter"
            :reload-key="reloadKey"
            @select="onSiteSelect"
          >
            <template #extra>
              <ASegmented v-model:value="siteMetric" :options="rankOptions" size="small" />
            </template>
          </SeriesChart>
        </ACol>
      </ARow>

      <ARow :gutter="[16, 16]" class="mb-4">
        <ACol :xs="24" :sm="12" :xl="6">
          <PieChart :title="$gettext('Status')" :slices="statusSlices" :loading="isLoading" @select="key => setField('status', key)" />
        </ACol>
        <ACol :xs="24" :sm="12" :xl="6">
          <TopPie :title="$gettext('Traffic by Site')" dimension="host" by="bytes" :filter="filter" :reload-key="reloadKey" @drill="drill" />
        </ACol>
        <ACol :xs="24" :sm="12" :xl="6">
          <TopPie :title="$gettext('Methods')" dimension="method" :filter="filter" :reload-key="reloadKey" @drill="drill" />
        </ACol>
        <ACol :xs="24" :sm="12" :xl="6">
          <TopPie :title="$gettext('Countries')" dimension="country" :label="countryLabel" :filter="filter" :reload-key="reloadKey" @drill="drill" />
        </ACol>
        <ACol :xs="24" :sm="12" :xl="6">
          <TopPie :title="$gettext('TLS Protocols')" dimension="tls_protocol" :filter="filter" :reload-key="reloadKey" @drill="drill" />
        </ACol>
        <ACol :xs="24" :sm="12" :xl="6">
          <TopPie :title="$gettext('Server Ports')" dimension="server_port" :filter="filter" :reload-key="reloadKey" @drill="drill" />
        </ACol>
      </ARow>

      <ARow :gutter="[16, 16]">
        <ACol v-for="item in BUSIEST" :key="item.dimension" :xs="24" :md="12" :xl="8">
          <TopTable
            :title="item.title()"
            :dimension="item.dimension"
            :by="rankBy"
            :filter="filter"
            :reload-key="reloadKey"
            @drill="drill"
          />
        </ACol>
      </ARow>
    </template>
  </div>
</template>
