<script setup lang="ts">
import type { DashboardAnalytics } from '@/api/nginx_log'
import { BarChart } from 'echarts/charts'
import { GridComponent, LegendComponent, TitleComponent, TooltipComponent } from 'echarts/components'
import { use } from 'echarts/core'
import { CanvasRenderer } from 'echarts/renderers'
import { storeToRefs } from 'pinia'
import VChart from 'vue-echarts'
import { useSettingsStore } from '@/pinia'
import { buildHourlyOption, buildHourlyStats } from '../chartOptions'

const props = defineProps<{
  dashboardData: DashboardAnalytics | null
  loading: boolean
  endDate?: string
}>()

use([
  BarChart,
  GridComponent,
  LegendComponent,
  TitleComponent,
  TooltipComponent,
  CanvasRenderer,
])

const { theme } = storeToRefs(useSettingsStore())

const option = computed(() => {
  if (!props.dashboardData?.hourly_stats)
    return {}

  return buildHourlyOption(
    buildHourlyStats(props.dashboardData.hourly_stats, props.endDate),
    {
      title: props.endDate
        ? `${$gettext('24-Hour UV/PV Statistics')} (${props.endDate})`
        : $gettext('24-Hour UV/PV Statistics'),
      xAxis: $gettext('Hour'),
      yAxis: $gettext('Count'),
    },
    theme.value === 'dark',
  )
})
</script>

<template>
  <ACard size="small" :loading="loading">
    <VChart
      v-if="dashboardData"
      class="hourly-chart"
      :option="option"
      autoresize
    />
  </ACard>
</template>

<style scoped>
.hourly-chart {
  height: 315px;
}
</style>
