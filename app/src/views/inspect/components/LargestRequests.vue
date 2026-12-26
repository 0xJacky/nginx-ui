<script setup lang="ts">
import type { LocationQueryRaw } from 'vue-router'
import type { InspectEventRow, InspectFilter } from '@/api/inspect'
import inspect from '@/api/inspect'
import { bytesToSize } from '@/lib/helper'

const props = withDefaults(defineProps<{
  filter: InspectFilter
  /** The query of the current selection, for the link to all of them. */
  query: LocationQueryRaw
  limit?: number
  reloadKey?: number
}>(), {
  limit: 8,
  reloadKey: 0,
})

const emit = defineEmits<{
  open: [id: number]
}>()

const rows = ref<InspectEventRow[]>([])
const isLoading = ref(false)
const hasError = ref(false)

const maxBytes = computed(() => Math.max(1, ...rows.value.map(r => r.bytes_received)))

async function load() {
  isLoading.value = true
  hasError.value = false
  try {
    const page = await inspect.getSortedEvents(props.filter, { column: 'bytes_received', desc: true }, 0, props.limit)
    rows.value = (page.events ?? []).filter(e => e.bytes_received > 0)
  }
  catch {
    hasError.value = true
    rows.value = []
  }
  finally {
    isLoading.value = false
  }
}

watch(() => [props.filter, props.reloadKey], load, { immediate: true, deep: true })

function share(row: InspectEventRow) {
  return `${Math.max(2, Math.round(row.bytes_received / maxBytes.value * 100))}%`
}
</script>

<template>
  <ACard size="small" :title="$gettext('Largest Requests')" :loading="isLoading && !rows.length" class="h-full">
    <template #extra>
      <RouterLink :to="{ path: '/intelligence/events', query: { ...query, sort: 'received', order: 'desc' } }">
        {{ $gettext('Show all') }}
      </RouterLink>
    </template>
    <AEmpty v-if="!rows.length && !isLoading" :description="hasError ? $gettext('Could not load') : $gettext('No data')" />
    <ul v-else class="m-0 list-none p-0">
      <li v-for="row in rows" :key="row.id" class="large-row">
        <button
          type="button"
          class="large-button"
          :title="`${row.method} ${row.host}${row.path}`"
          @click="emit('open', row.id)"
        >
          <span class="large-bar" :style="{ width: share(row) }" />
          <span class="large-label truncate">
            <span class="font-semibold">{{ row.method }}</span>
            {{ row.host }}{{ row.path }}
          </span>
          <span class="large-value">{{ bytesToSize(row.bytes_received) }}</span>
        </button>
        <div class="large-meta">
          {{ row.client }}
        </div>
      </li>
    </ul>
  </ACard>
</template>

<style scoped>
.large-row + .large-row {
  margin-top: 6px;
}

.large-button {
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

.large-button:hover,
.large-button:focus-visible {
  background: rgba(37, 125, 224, 0.08);
}

.large-bar {
  position: absolute;
  inset: 0 auto 0 0;
  border-radius: 4px;
  background: rgba(37, 125, 224, 0.14);
  pointer-events: none;
}

.dark .large-bar {
  background: rgba(51, 140, 237, 0.22);
}

.large-label {
  position: relative;
  flex: 1;
  min-width: 0;
}

.large-value {
  position: relative;
  font-variant-numeric: tabular-nums;
}

.large-meta {
  padding: 0 6px;
  font-size: 12px;
  color: #666;
}

.dark .large-meta {
  color: #9c9c9c;
}
</style>
