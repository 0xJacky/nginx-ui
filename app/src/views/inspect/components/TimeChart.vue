<script setup lang="ts">
import type { TimeChartKind } from '../chartOptions'
import type { InspectPoint } from '@/api/inspect'
import { BarChart, LineChart } from 'echarts/charts'
import { GridComponent, LegendComponent, TooltipComponent } from 'echarts/components'
import { use } from 'echarts/core'
import { CanvasRenderer } from 'echarts/renderers'
import { storeToRefs } from 'pinia'
import VChart from 'vue-echarts'
import { useSettingsStore } from '@/pinia'
import { buildTimeOption } from '../chartOptions'

const props = defineProps<{
  kind: TimeChartKind
  title: string
  points: InspectPoint[]
  loading: boolean
}>()

use([
  BarChart,
  LineChart,
  GridComponent,
  LegendComponent,
  TooltipComponent,
  CanvasRenderer,
])

const { theme } = storeToRefs(useSettingsStore())

const option = computed(() => buildTimeOption(props.kind, props.points, theme.value === 'dark', {
  status_2xx: '2xx',
  status_3xx: '3xx',
  status_4xx: '4xx',
  status_5xx: '5xx',
  avg_ms: $gettext('Average'),
  p95_ms: $gettext('95th percentile'),
  findings: $gettext('Findings'),
}))
</script>

<template>
  <ACard size="small" :title="title" :loading="loading && !points.length">
    <AEmpty v-if="!points.length" :description="$gettext('No data in this range')" />
    <VChart v-else class="time-chart" :option="option" autoresize />
  </ACard>
</template>

<style scoped>
.time-chart {
  height: 240px;
}
</style>
