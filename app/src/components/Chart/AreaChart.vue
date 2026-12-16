<script setup lang="ts">
import type { Series } from '@/components/Chart/types'
import { LineChart } from 'echarts/charts'
import { GridComponent, LegendComponent } from 'echarts/components'
import { use } from 'echarts/core'
import { CanvasRenderer } from 'echarts/renderers'
import { storeToRefs } from 'pinia'
import VChart from 'vue-echarts'
import { buildAreaOption } from '@/components/Chart/options'
import { useSettingsStore } from '@/pinia'

const props = defineProps<{
  series: Series[]
  max?: number
  yFormatter?: (value: number) => string
}>()

use([
  LineChart,
  GridComponent,
  LegendComponent,
  CanvasRenderer,
])

const { theme } = storeToRefs(useSettingsStore())

const option = computed(() => buildAreaOption({
  series: props.series,
  isDark: theme.value === 'dark',
  max: props.max,
  yFormatter: props.yFormatter,
}))
</script>

<template>
  <VChart
    class="area-chart"
    :option="option"
    autoresize
  />
</template>

<style scoped>
.area-chart {
  height: 215px;
}
</style>
