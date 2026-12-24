<script setup lang="ts">
import type { SplitSeries } from '../chartOptions'
import type { InspectDimension, InspectFilter, InspectSeries } from '@/api/inspect'
import { BarChart } from 'echarts/charts'
import { GridComponent, LegendComponent, TooltipComponent } from 'echarts/components'
import { use } from 'echarts/core'
import { CanvasRenderer } from 'echarts/renderers'
import { storeToRefs } from 'pinia'
import VChart from 'vue-echarts'
import inspect from '@/api/inspect'
import { useSettingsStore } from '@/pinia'
import { buildSeriesOption } from '../chartOptions'

const props = withDefaults(defineProps<{
  title: string
  dimension: InspectDimension
  filter: InspectFilter
  metric?: 'requests' | 'bytes'
  limit?: number
  reloadKey?: number
  /** Names a value for the legend, such as a country code. */
  label?: (value: string) => string
}>(), {
  metric: 'requests',
  limit: 6,
  reloadKey: 0,
  label: undefined,
})

const emit = defineEmits<{
  /** A click on a bar: its time in Unix milliseconds, its value and the bucket in seconds. */
  select: [time: number, value: string, bucket: number]
}>()

use([
  BarChart,
  GridComponent,
  LegendComponent,
  TooltipComponent,
  CanvasRenderer,
])

const { theme } = storeToRefs(useSettingsStore())
const data = ref<InspectSeries | null>(null)
const isLoading = ref(false)
const hasError = ref(false)

async function load() {
  isLoading.value = true
  hasError.value = false
  try {
    data.value = await inspect.getSeries(props.filter, props.dimension, props.metric, props.limit)
  }
  catch {
    hasError.value = true
    data.value = null
  }
  finally {
    isLoading.value = false
  }
}

watch(() => [
  props.filter,
  props.dimension,
  props.metric,
  props.limit,
  props.reloadKey,
], load, { immediate: true, deep: true })

const series = computed<SplitSeries[]>(() => {
  if (!data.value)
    return []
  const keys: SplitSeries[] = data.value.keys.map(k => ({
    key: k,
    label: k
      ? (props.label?.(k) ?? k)
      : $gettext('(none)'),
  }))
  if (data.value.other) {
    keys.push({
      key: '\u0000other',
      label: $gettext('Other'),
      other: true,
    })
  }
  return keys
})

const option = computed(() => buildSeriesOption(series.value, data.value?.points ?? [], theme.value === 'dark', props.metric === 'bytes'))

function onClick(params: { value?: unknown, seriesId?: string }) {
  const s = series.value.find(x => x.key === params.seriesId)
  const time = Array.isArray(params.value)
    ? Number(params.value[0])
    : Number.NaN
  if (s && !s.other && Number.isFinite(time) && data.value)
    emit('select', time, s.key, data.value.bucket)
}
</script>

<template>
  <ACard size="small" :title="title" :loading="isLoading && !data" class="h-full">
    <template #extra>
      <slot name="extra" />
    </template>
    <AEmpty v-if="!data?.points.length || !series.length" :description="hasError ? $gettext('Could not load') : $gettext('No data in this range')" />
    <VChart v-else class="series-chart cursor-pointer" :option="option" autoresize @click="onClick" />
  </ACard>
</template>

<style scoped>
.series-chart {
  height: 260px;
}
</style>
