<script setup lang="ts">
import type { ECElementEvent } from 'echarts'
import type { PieSlice } from '../chartOptions'
import { PieChart } from 'echarts/charts'
import { TooltipComponent } from 'echarts/components'
import { use } from 'echarts/core'
import { CanvasRenderer } from 'echarts/renderers'
import { storeToRefs } from 'pinia'
import VChart from 'vue-echarts'
import { useSettingsStore } from '@/pinia'
import { buildPieOption, formatBytes, pieColors } from '../chartOptions'
import { formatCount } from '../labels'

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
  TooltipComponent,
  CanvasRenderer,
])

const { theme } = storeToRefs(useSettingsStore())
const isDark = computed(() => theme.value === 'dark')
const option = computed(() => buildPieOption(props.slices, isDark.value, props.bytes))

const total = computed(() => props.slices.reduce((sum, s) => sum + s.value, 0))

/** The legend rows: each slice with its color, value and share. */
const legend = computed(() => {
  const colors = pieColors(props.slices, isDark.value)
  return props.slices.map((s, i) => {
    const share = total.value
      ? s.value / total.value
      : 0
    return {
      ...s,
      color: colors[i],
      display: props.bytes
        ? formatBytes(s.value)
        : formatCount(s.value),
      share: `${(share * 100).toFixed(share < 0.1
        ? 1
        : 0)}%`,
    }
  })
})

function select(key: string | undefined) {
  const slice = props.slices.find(s => s.key === key)
  if (slice && !slice.other)
    emit('select', slice.key)
}

function onClick(params: ECElementEvent) {
  select((params.data as { id?: string } | undefined)?.id)
}
</script>

<template>
  <ACard size="small" :title="title" :loading="loading && !slices.length" class="h-full">
    <AEmpty v-if="!slices.length" :description="$gettext('No data in this range')" />
    <template v-else>
      <VChart class="pie-chart cursor-pointer" :option="option" autoresize @click="onClick" />
      <ul class="m-0 mt-3 list-none p-0">
        <li v-for="row in legend" :key="row.key">
          <button
            type="button"
            class="pie-legend-row"
            :disabled="row.other"
            :title="row.other ? row.label : $gettext('Filter by %{value}', { value: row.label })"
            @click="select(row.key)"
          >
            <span class="pie-swatch" :style="{ background: row.color }" />
            <span class="min-w-0 flex-1 truncate">{{ row.label }}</span>
            <span class="pie-number">{{ row.display }}</span>
            <span class="pie-number pie-share">{{ row.share }}</span>
          </button>
        </li>
      </ul>
    </template>
  </ACard>
</template>

<style scoped>
.pie-chart {
  height: 160px;
}

.pie-legend-row {
  display: flex;
  width: 100%;
  align-items: center;
  gap: 8px;
  padding: 2px 4px;
  border: 0;
  border-radius: 4px;
  background: transparent;
  color: inherit;
  font: inherit;
  font-size: 12px;
  text-align: left;
  cursor: pointer;
}

.pie-legend-row:not(:disabled):hover,
.pie-legend-row:focus-visible {
  background: rgba(37, 125, 224, 0.08);
}

.pie-legend-row:disabled {
  cursor: default;
}

.pie-swatch {
  flex: none;
  width: 10px;
  height: 10px;
  border-radius: 2px;
}

.pie-number {
  font-variant-numeric: tabular-nums;
}

.pie-share {
  min-width: 44px;
  text-align: right;
  color: #666;
}

.dark .pie-share {
  color: #9c9c9c;
}
</style>
