<script setup lang="ts">
import type { InspectPoint } from '@/api/inspect'
import { useStorage } from '@vueuse/core'
import TimeChart from './TimeChart.vue'

export type DataMode = 'transferring' | 'completed'

defineProps<{
  title: string
  points: InspectPoint[]
  loading: boolean
}>()

const emit = defineEmits<{
  /** A click in the chart: the time under it, the series hit and the mode shown. */
  select: [time: number, series: string, mode: DataMode]
}>()

// Kept between visits and shared by the charts of every page.
const mode = useStorage<DataMode>('inspect-data-mode', 'transferring')

const modeOptions = computed(() => [
  {
    label: $gettext('Transferring'),
    value: 'transferring',
    title: $gettext('The bytes of each minute, a long download counted over the time it ran'),
  },
  {
    label: $gettext('Completed'),
    value: 'completed',
    title: $gettext('The whole size of the requests that ended in each minute'),
  },
])
</script>

<template>
  <TimeChart
    :kind="mode === 'completed' ? 'completed' : 'bandwidth'"
    drillable
    :title="title"
    :points="points"
    :loading="loading"
    @select="(time, series) => emit('select', time, series, mode)"
  >
    <template #extra>
      <ASegmented v-model:value="mode" :options="modeOptions" size="small" />
    </template>
  </TimeChart>
</template>
