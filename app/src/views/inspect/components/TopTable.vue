<script setup lang="ts">
import type { InspectDimension, InspectFilter, InspectTopRow } from '@/api/inspect'
import inspect from '@/api/inspect'
import { categoryLabel, countryLabel, fieldLabel, formatCount, formatMs, statusLabel } from '../labels'

const props = withDefaults(defineProps<{
  dimension: InspectDimension
  filter: InspectFilter
  limit?: number
  /** Changes on every refresh, so the panel reloads with the others. */
  reloadKey?: number
}>(), {
  limit: 8,
  reloadKey: 0,
})

const emit = defineEmits<{
  drill: [dimension: InspectDimension, value: string]
}>()

const rows = ref<InspectTopRow[]>([])
const isLoading = ref(false)
const hasError = ref(false)

const maxRequests = computed(() => Math.max(1, ...rows.value.map(r => r.requests)))

async function load() {
  isLoading.value = true
  hasError.value = false
  try {
    const res = await inspect.getTop(props.filter, props.dimension, props.limit)
    rows.value = res.rows ?? []
  }
  catch {
    hasError.value = true
    rows.value = []
  }
  finally {
    isLoading.value = false
  }
}

watch(() => [props.filter, props.dimension, props.reloadKey], load, { immediate: true, deep: true })

function display(row: InspectTopRow) {
  if (!row.value)
    return $gettext('(none)')
  if (props.dimension === 'country')
    return countryLabel(row.value)
  if (props.dimension === 'status')
    return statusLabel(row.value)
  if (props.dimension === 'category')
    return categoryLabel(row.value)
  return row.value
}

function share(row: InspectTopRow) {
  return `${Math.max(2, Math.round(row.requests / maxRequests.value * 100))}%`
}
</script>

<template>
  <ACard size="small" :title="fieldLabel(dimension)" :loading="isLoading && !rows.length" class="h-full">
    <AEmpty v-if="!rows.length && !isLoading" :image="undefined" :description="hasError ? $gettext('Could not load') : $gettext('No data')" />
    <ul v-else class="top-list m-0 list-none p-0">
      <li v-for="row in rows" :key="row.value" class="top-row">
        <button
          type="button"
          class="top-button"
          :title="$gettext('Filter by %{value}', { value: row.value })"
          @click="emit('drill', dimension, row.value)"
        >
          <span class="top-bar" :style="{ width: share(row) }" />
          <span class="top-label truncate">{{ display(row) }}</span>
          <span class="top-value">{{ formatCount(row.requests) }}</span>
        </button>
        <div class="top-meta">
          <span v-if="row.errors" class="text-pink-600 dark:text-pink-400">{{ $gettext('5xx') }} {{ formatCount(row.errors) }}</span>
          <span v-if="row.denied">{{ $gettext('4xx') }} {{ formatCount(row.denied) }}</span>
          <span v-if="row.flagged" class="text-red-600 dark:text-red-400">{{ $gettext('Flagged') }} {{ formatCount(row.flagged) }}</span>
          <span v-if="row.avg_ms">{{ $gettext('avg') }} {{ formatMs(row.avg_ms) }}</span>
          <span v-if="row.clients > 1">{{ $ngettext('%{n} client', '%{n} clients', row.clients, { n: formatCount(row.clients) }) }}</span>
        </div>
      </li>
    </ul>
  </ACard>
</template>

<style scoped>
.top-row + .top-row {
  margin-top: 6px;
}

.top-button {
  position: relative;
  display: flex;
  width: 100%;
  align-items: center;
  gap: 8px;
  padding: 3px 6px;
  border: 0;
  border-radius: 4px;
  background: transparent;
  color: inherit;
  font: inherit;
  text-align: left;
  cursor: pointer;
}

.top-button:hover,
.top-button:focus-visible {
  background: rgba(37, 125, 224, 0.08);
}

.top-bar {
  position: absolute;
  inset: 0 auto 0 0;
  border-radius: 4px;
  background: rgba(37, 125, 224, 0.14);
  pointer-events: none;
}

.dark .top-bar {
  background: rgba(51, 140, 237, 0.22);
}

.top-label {
  position: relative;
  flex: 1;
  min-width: 0;
}

.top-value {
  position: relative;
  font-variant-numeric: tabular-nums;
}

.top-meta {
  display: flex;
  flex-wrap: wrap;
  gap: 4px 10px;
  padding: 0 6px;
  font-size: 12px;
  color: #666;
}

.dark .top-meta {
  color: #9c9c9c;
}
</style>
