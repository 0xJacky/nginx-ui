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
  /** Shows that a click drills into the bucket under the pointer. */
  drillable?: boolean
}>()

const emit = defineEmits<{
  /** A click in the chart: the time under it, in Unix milliseconds, and the series hit. */
  select: [time: number, series: string]
}>()

const chart = useTemplateRef<InstanceType<typeof VChart>>('chart')

function onClick(params: { value?: unknown, seriesId?: string, event?: { offsetX: number } }) {
  let time = Array.isArray(params.value)
    ? Number(params.value[0])
    : Number.NaN
  if (!Number.isFinite(time) && params.event)
    time = Number(chart.value?.convertFromPixel({ xAxisIndex: 0 }, params.event.offsetX))
  if (Number.isFinite(time))
    emit('select', time, params.seriesId ?? '')
}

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
  bytes_sent: $gettext('Sent'),
  bytes_received: $gettext('Received'),
  completed_sent: $gettext('Sent'),
  completed_received: $gettext('Received'),
}))
</script>

<template>
  <ACard size="small" :title="title" :loading="loading && !points.length">
    <template #extra>
      <slot name="extra" />
    </template>
    <AEmpty v-if="!points.length" :description="$gettext('No data in this range')" />
    <VChart
      v-else
      ref="chart"
      class="time-chart"
      :class="{ 'cursor-pointer': drillable }"
      :option="option"
      autoresize
      @click="onClick"
    />
  </ACard>
</template>

<style scoped>
.time-chart {
  height: 240px;
}
</style>
