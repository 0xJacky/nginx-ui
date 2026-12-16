<script setup lang="ts">
import type { DashboardAnalytics } from '@/api/nginx_log'
import { LineChart } from 'echarts/charts'
import { GridComponent, LegendComponent, TitleComponent, TooltipComponent } from 'echarts/components'
import { use } from 'echarts/core'
import { CanvasRenderer } from 'echarts/renderers'
import { storeToRefs } from 'pinia'
import VChart from 'vue-echarts'
import { useSettingsStore } from '@/pinia'
import { buildDailyOption } from '../chartOptions'

const props = defineProps<{
  dashboardData: DashboardAnalytics | null
  loading: boolean
}>()

use([
  LineChart,
  GridComponent,
  LegendComponent,
  TitleComponent,
  TooltipComponent,
  CanvasRenderer,
])

const { theme } = storeToRefs(useSettingsStore())

const option = computed(() => {
  if (!props.dashboardData?.daily_stats)
    return {}

  return buildDailyOption(
    props.dashboardData.daily_stats,
    {
      title: $gettext('Daily Access Trends'),
      xAxis: $gettext('Date'),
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
      class="daily-trends-chart"
      :option="option"
      autoresize
    />
  </ACard>
</template>

<style scoped>
.daily-trends-chart {
  height: 315px;
}
</style>
