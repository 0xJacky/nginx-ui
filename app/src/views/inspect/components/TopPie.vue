<script setup lang="ts">
import type { PieSlice } from '../chartOptions'
import type { InspectDimension, InspectFilter, InspectTopBy, InspectTopRow, InspectTopTotal } from '@/api/inspect'
import inspect from '@/api/inspect'
import PieChart from './PieChart.vue'

const props = withDefaults(defineProps<{
  title: string
  dimension: InspectDimension
  filter: InspectFilter
  by?: InspectTopBy
  limit?: number
  reloadKey?: number
  /** Names a value, such as a country code. */
  label?: (value: string) => string
}>(), {
  by: 'requests',
  limit: 6,
  reloadKey: 0,
  label: undefined,
})

const emit = defineEmits<{
  drill: [dimension: InspectDimension, value: string]
}>()

const rows = ref<InspectTopRow[]>([])
const total = ref<InspectTopTotal>()
const isLoading = ref(false)

async function load() {
  isLoading.value = true
  try {
    const res = await inspect.getTop(props.filter, props.dimension, props.limit, props.by, true)
    rows.value = res.rows ?? []
    total.value = res.total
  }
  catch {
    rows.value = []
    total.value = undefined
  }
  finally {
    isLoading.value = false
  }
}

watch(() => [
  props.filter,
  props.dimension,
  props.by,
  props.limit,
  props.reloadKey,
], load, { immediate: true, deep: true })

/** A key no value can have, for the rest beyond the top values. */
const OTHER_KEY = '\u0000other'

const slices = computed<PieSlice[]>(() => {
  const top = rows.value.map(r => ({
    key: r.value,
    label: r.value
      ? (props.label?.(r.value) ?? r.value)
      : $gettext('(none)'),
    value: props.by === 'requests'
      ? r.requests
      : r.bytes + (r.bytes_received ?? 0),
  })).filter(s => s.value > 0)
  if (!total.value)
    return top
  const all = props.by === 'requests'
    ? total.value.requests
    : total.value.bytes + total.value.bytes_received
  const rest = all - top.reduce((sum, s) => sum + s.value, 0)
  return rest > 0
    ? [
        ...top,
        {
          key: OTHER_KEY,
          label: $gettext('Other'),
          value: rest,
          other: true,
        },
      ]
    : top
})
</script>

<template>
  <PieChart
    :title="title"
    :slices="slices"
    :loading="isLoading"
    :bytes="by !== 'requests'"
    @select="key => emit('drill', dimension, key)"
  />
</template>
