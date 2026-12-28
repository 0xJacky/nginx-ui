<script setup lang="ts">
import type { InspectColumn } from './composables/useInspectTable'
import type { InspectDimension, InspectFindingRow, InspectStatus } from '@/api/inspect'
import inspect from '@/api/inspect'
import ColumnSettings from './components/ColumnSettings.vue'
import CopyValue from './components/CopyValue.vue'
import EventDrawer from './components/EventDrawer.vue'
import ExportButton from './components/ExportButton.vue'
import InspectFilterBar from './components/InspectFilterBar.vue'
import InspectStatusAlert from './components/InspectStatusAlert.vue'
import SelectionBar from './components/SelectionBar.vue'
import SeverityTag from './components/SeverityTag.vue'
import TopTable from './components/TopTable.vue'
import { actsOnItsOwn, useCopySelection } from './composables/useCopySelection'
import { useInspectFilter } from './composables/useInspectFilter'
import { inspectTableClass, useInspectTable } from './composables/useInspectTable'
import { useTimeFormat } from './composables/useTimeFormat'
import { categoryLabel, originLabel } from './labels'

const { filter, fields, range, timeWindow, setWindow, active, setRange, setField, drill, reset, refresh } = useInspectFilter()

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

/** The rows ticked for "Copy as JSON". */
const { selectedKeys, rowSelection, clear: clearSelection, copySelected } = useCopySelection(rows, r => r.id, r => r, [filter])

const { timeFormat, formatTime, fullTime } = useTimeFormat()

function byText<K extends keyof InspectFindingRow>(key: K) {
  return (a: InspectFindingRow, b: InspectFindingRow) => String(a[key] ?? '').localeCompare(String(b[key] ?? ''))
}

const columnDefs = computed<InspectColumn<InspectFindingRow>[]>(() => [
  {
    title: $gettext('Time'),
    key: 'ts',
    width: timeFormat.value === 'time' || timeFormat.value === 'relative'
      ? 120
      : 200,
    compare: (a, b) => a.ts - b.ts,
  },
  {
    title: $gettext('Severity'),
    key: 'severity',
    width: 170,
    compare: (a, b) => a.severity - b.severity,
  },
  {
    title: $gettext('Finding'),
    key: 'title',
    width: 280,
    ellipsis: true,
    compare: byText('title'),
  },
  {
    title: $gettext('Evidence'),
    key: 'evidence',
    width: 260,
    ellipsis: true,
  },
  {
    title: $gettext('Client'),
    key: 'client',
    width: 150,
    ellipsis: true,
    compare: byText('client'),
  },
  {
    title: $gettext('Country'),
    key: 'country',
    width: 170,
    ellipsis: true,
    compare: byText('country'),
  },
  {
    title: $gettext('Host'),
    key: 'host',
    width: 200,
    ellipsis: true,
    compare: byText('host'),
  },
])

const table = useInspectTable<InspectFindingRow>('findings', columnDefs)

function rowClassName(row: InspectFindingRow) {
  return row.event_id
    ? 'cursor-pointer'
    : ''
}

function rowProps(row: InspectFindingRow) {
  return {
    onClick: (event: MouseEvent) => {
      if (!row.event_id || actsOnItsOwn(event.target))
        return
      selectedId.value = row.event_id
      isDrawerOpen.value = true
    },
  }
}
</script>

<template>
  <div class="overflow-x-clip">
    <InspectStatusAlert :status="status" />
    <ACard size="small" class="mb-4">
      <InspectFilterBar
        :range="range"
        :time-window="timeWindow"
        :active="active"
        :fields="fields"
        :loading="isLoading"
        @update:range="setRange"
        @set="setField"
        @reset="reset"
        @clear-window="setWindow(null)"
        @refresh="refresh"
      />
    </ACard>

    <ARow v-if="status?.running" :gutter="[16, 16]" class="mb-4">
      <ACol v-for="dimension in PANELS" :key="dimension" :xs="24" :md="12" :xl="8">
        <TopTable :dimension="dimension" :filter="flaggedFilter" :limit="6" @drill="drill" />
      </ACol>
    </ARow>

    <ACard size="small" :title="$gettext('Findings')">
      <template #extra>
        <AFlex align="center" gap="small" wrap>
          <SelectionBar :count="selectedKeys.length" @copy="copySelected" @clear="clearSelection" />
          <ExportButton kind="findings" :filter="filter" />
        </AFlex>
        <ColumnSettings
          :choices="table.choices.value"
          @visible="table.setVisible"
          @move="table.move"
          @reset="table.reset"
        />
      </template>
      <ATable
        :class="inspectTableClass"
        size="small"
        :columns="table.columns.value"
        :data-source="rows"
        :loading="isLoading"
        :pagination="false"
        :scroll="{ x: table.scrollX.value }"
        :on-row="rowProps"
        :row-selection="rowSelection"
        :row-class-name="rowClassName"
        row-key="id"
        @resize-column="table.onResize"
      >
        <template #bodyCell="{ column, record }">
          <template v-if="column.key === 'ts'">
            <ATooltip :title="fullTime(record.ts)">
              <CopyValue :value="fullTime(record.ts)">
                <span class="tabular-nums">{{ formatTime(record.ts) }}</span>
              </CopyValue>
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
            <CopyValue :value="record.evidence">
              <span v-if="record.field" class="mr-1 text-gray-500 dark:text-gray-400">{{ record.field }}</span>
              <code class="text-xs">{{ record.evidence }}</code>
            </CopyValue>
          </template>
          <template v-else-if="column.key === 'client'">
            <CopyValue :value="record.client">
              <span class="tabular-nums">{{ record.client }}</span>
            </CopyValue>
          </template>
          <template v-else-if="column.key === 'country'">
            {{ originLabel(record.country, record.client) }}
          </template>
          <template v-else-if="column.key === 'host'">
            <div class="truncate">
              <CopyValue :value="record.host" />
            </div>
            <div class="truncate text-xs text-gray-500 dark:text-gray-400">
              <CopyValue :value="record.path" />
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
