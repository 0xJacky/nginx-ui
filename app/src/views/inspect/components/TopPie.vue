<script setup lang="ts">
import type { PieSlice } from '../chartOptions'
import type { InspectDimension, InspectFilter, InspectTopBy, InspectTopRow } from '@/api/inspect'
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
const isLoading = ref(false)

async function load() {
  isLoading.value = true
  try {
    rows.value = (await inspect.getTop(props.filter, props.dimension, props.limit, props.by)).rows ?? []
  }
  catch {
    rows.value = []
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

const slices = computed<PieSlice[]>(() => rows.value.map(r => ({
  key: r.value,
  label: r.value
    ? (props.label?.(r.value) ?? r.value)
    : $gettext('(none)'),
  value: props.by === 'requests'
    ? r.requests
    : r.bytes + (r.bytes_received ?? 0),
})).filter(s => s.value > 0))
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
