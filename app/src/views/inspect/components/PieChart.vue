<script setup lang="ts">
import type { ECElementEvent } from 'echarts'
import type { PieSlice } from '../chartOptions'
import { PieChart } from 'echarts/charts'
import { LegendComponent, TooltipComponent } from 'echarts/components'
import { use } from 'echarts/core'
import { CanvasRenderer } from 'echarts/renderers'
import { storeToRefs } from 'pinia'
import VChart from 'vue-echarts'
import { useSettingsStore } from '@/pinia'
import { buildPieOption } from '../chartOptions'

const props = withDefaults(defineProps<{
  title: string
  slices: PieSlice[]
  loading?: boolean
  /** The values are bytes. */
  bytes?: boolean
}>(), {
  loading: false,
  bytes: false,
})

const emit = defineEmits<{
  /** A click on a slice, with its key. "Other" is not drillable. */
  select: [key: string]
}>()

use([
  PieChart,
  LegendComponent,
  TooltipComponent,
  CanvasRenderer,
])

const { theme } = storeToRefs(useSettingsStore())
const option = computed(() => buildPieOption(props.slices, theme.value === 'dark', props.bytes))

function onClick(params: ECElementEvent) {
  const id = (params.data as { id?: string } | undefined)?.id
  const slice = props.slices.find(s => s.key === id)
  if (slice && !slice.other)
    emit('select', slice.key)
}
</script>

<template>
  <ACard size="small" :title="title" :loading="loading && !slices.length" class="h-full">
    <AEmpty v-if="!slices.length" :description="$gettext('No data in this range')" />
    <VChart v-else class="pie-chart cursor-pointer" :option="option" autoresize @click="onClick" />
  </ACard>
</template>

<style scoped>
.pie-chart {
  height: 250px;
}
</style>
