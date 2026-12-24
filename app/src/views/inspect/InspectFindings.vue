<script setup lang="ts">
import type { InspectDimension, InspectFindingRow, InspectStatus } from '@/api/inspect'
import dayjs from 'dayjs'
import inspect from '@/api/inspect'
import EventDrawer from './components/EventDrawer.vue'
import InspectFilterBar from './components/InspectFilterBar.vue'
import InspectStatusAlert from './components/InspectStatusAlert.vue'
import SeverityTag from './components/SeverityTag.vue'
import TopTable from './components/TopTable.vue'
import { useInspectFilter } from './composables/useInspectFilter'
import { categoryLabel, countryLabel } from './labels'

const { filter, fields, range, active, setRange, setField, drill, reset, refresh } = useInspectFilter()

const status = ref<InspectStatus | null>(null)
const rows = ref<InspectFindingRow[]>([])
const next = ref(0)
const isLoading = ref(false)
const selectedId = ref<number | null>(null)
const isDrawerOpen = ref(false)

// Findings are always flagged, so the panels count the flagged requests.
const flaggedFilter = computed(() => ({ ...filter.value, flagged: true }))
const PANELS: InspectDimension[] = [
  'rule',
  'category',
  'client',
  'country',
  'host',
  'path',
]

async function load(more = false) {
  isLoading.value = true
  try {
    if (!more)
      status.value = await inspect.getStatus()
    if (!status.value?.running)
      return
    const page = await inspect.getFindings(filter.value, more
      ? next.value
      : undefined)
    rows.value = more
      ? [
          ...rows.value,
          ...(page.findings ?? []),
        ]
      : (page.findings ?? [])
    next.value = page.next
  }
  catch {
    // The request layer shows the error.
  }
  finally {
    isLoading.value = false
  }
}

watch(filter, () => load(), { immediate: true, deep: true })

const columns = computed(() => [
  {
    title: $gettext('Time'),
    key: 'ts',
    width: 110,
  },
  {
    title: $gettext('Severity'),
    key: 'severity',
    width: 120,
  },
  {
    title: $gettext('Finding'),
    key: 'title',
    ellipsis: true,
  },
  {
    title: $gettext('Evidence'),
    key: 'evidence',
    ellipsis: true,
  },
  {
    title: $gettext('Client'),
    key: 'client',
    width: 150,
  },
  {
    title: $gettext('Country'),
    key: 'country',
    width: 170,
    ellipsis: true,
  },
  {
    title: $gettext('Host'),
    key: 'host',
    width: 180,
    ellipsis: true,
  },
])

function rowClassName(row: InspectFindingRow) {
  return row.event_id
    ? 'cursor-pointer'
    : ''
}

function rowProps(row: InspectFindingRow) {
  return {
    onClick: (event: MouseEvent) => {
      if (!row.event_id || (event.target as HTMLElement).closest('button, a'))
        return
      selectedId.value = row.event_id
      isDrawerOpen.value = true
    },
  }
}
</script>

<template>
  <div>
    <InspectStatusAlert :status="status" />
    <ACard size="small" class="mb-4">
      <InspectFilterBar
        :range="range"
        :active="active"
        :fields="fields"
        :loading="isLoading"
        @update:range="setRange"
        @set="setField"
        @reset="reset"
        @refresh="refresh"
      />
    </ACard>

    <ARow v-if="status?.running" :gutter="[16, 16]" class="mb-4">
      <ACol v-for="dimension in PANELS" :key="dimension" :xs="24" :md="12" :xl="8">
        <TopTable :dimension="dimension" :filter="flaggedFilter" :limit="6" @drill="drill" />
      </ACol>
    </ARow>

    <ACard size="small" :title="$gettext('Findings')">
      <ATable
        size="small"
        :columns="columns"
        :data-source="rows"
        :loading="isLoading"
        :pagination="false"
        :scroll="{ x: 1150 }"
        :on-row="rowProps"
        :row-class-name="rowClassName"
        row-key="id"
      >
        <template #bodyCell="{ column, record }">
          <template v-if="column.key === 'ts'">
            <ATooltip :title="dayjs(record.ts).format('YYYY-MM-DD HH:mm:ss.SSS')">
              {{ dayjs(record.ts).format('MM-DD HH:mm') }}
            </ATooltip>
          </template>
          <template v-else-if="column.key === 'severity'">
            <SeverityTag :severity="record.severity" />
          </template>
          <template v-else-if="column.key === 'title'">
            <div class="truncate">
              {{ record.title }}
            </div>
            <div class="truncate text-xs text-gray-500 dark:text-gray-400">
              {{ categoryLabel(record.category) }} · {{ record.rule }}
            </div>
          </template>
          <template v-else-if="column.key === 'evidence'">
            <span v-if="record.field" class="mr-1 text-gray-500 dark:text-gray-400">{{ record.field }}</span>
            <code class="text-xs">{{ record.evidence }}</code>
          </template>
          <template v-else-if="column.key === 'client'">
            <span class="tabular-nums">{{ record.client }}</span>
          </template>
          <template v-else-if="column.key === 'country'">
            {{ countryLabel(record.country) }}
          </template>
          <template v-else-if="column.key === 'host'">
            <div class="truncate">
              {{ record.host }}
            </div>
            <div class="truncate text-xs text-gray-500 dark:text-gray-400">
              {{ record.path }}
            </div>
          </template>
        </template>
      </ATable>
      <div v-if="next" class="mt-4 text-center">
        <AButton :loading="isLoading" @click="load(true)">
          {{ $gettext('Load more') }}
        </AButton>
      </div>
    </ACard>

    <EventDrawer v-model:open="isDrawerOpen" :event-id="selectedId" @filter="(key, value) => setField(key, value)" />
  </div>
</template>
