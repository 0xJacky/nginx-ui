<script setup lang="ts">
import type { InspectEventSort, InspectExportFormat, InspectFilter } from '@/api/inspect'
import { DownloadOutlined } from '@antdv-next/icons'
import { useStorage } from '@vueuse/core'
import { message } from 'antdv-next'
import inspect, { INSPECT_EXPORT_MAX_ROWS } from '@/api/inspect'

const props = withDefaults(defineProps<{
  kind: 'events' | 'findings'
  filter: InspectFilter
  /** Requests only: exports in the order the table shows. */
  sort?: InspectEventSort | null
}>(), {
  sort: null,
})

const FORMATS: InspectExportFormat[] = ['csv', 'tsv', 'json', 'ndjson']

const stored = useStorage<string>('inspect_export_format', 'csv')
/** The stored format, csv for one no longer offered, such as Excel. */
const format = computed<InspectExportFormat>({
  get: () => FORMATS.includes(stored.value as InspectExportFormat)
    ? stored.value as InspectExportFormat
    : 'csv',
  set: value => {
    stored.value = value
  },
})
const limit = useStorage<number>('inspect_export_limit', 10000)
const isOpen = ref(false)
const isExporting = ref(false)

const formats = computed(() => [
  {
    value: 'csv',
    label: $gettext('CSV (opens in Excel)'),
  },
  {
    value: 'tsv',
    label: $gettext('TSV'),
  },
  {
    value: 'json',
    label: $gettext('JSON'),
  },
  {
    value: 'ndjson',
    label: $gettext('NDJSON (one object a line)'),
  },
])

const limits = computed(() => [
  1000,
  10000,
  50000,
  INSPECT_EXPORT_MAX_ROWS,
].map(value => ({
  value,
  label: $gettext('Up to %{n} rows', {
    n: value.toLocaleString(),
  }),
})))

/** Where a format keeps the filters, if it does. */
const filtersNote = computed(() => {
  switch (format.value) {
    case 'json':
      return $gettext('The filters come first, then the rows.')
    case 'ndjson':
      return $gettext('The first line holds the filters.')
    default:
      return $gettext('Choose JSON to keep the filters with the rows.')
  }
})

function save(blob: Blob, name: string) {
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = name
  document.body.appendChild(link)
  link.click()
  link.remove()
  URL.revokeObjectURL(url)
}

async function download() {
  isExporting.value = true
  try {
    const wanted = format.value
    const blob = await inspect.exportRows(props.filter, {
      kind: props.kind,
      format: wanted,
      limit: limit.value,
      sort: props.kind === 'events'
        ? props.sort
        : null,
    })
    const stamp = new Date().toISOString().replace(/[-:]/g, '').replace('T', '-').slice(0, 15)
    save(blob, `nginx-ui-${props.kind === 'events'
      ? 'requests'
      : 'findings'}-${stamp}.${wanted}`)
    isOpen.value = false
  }
  catch {
    message.error($gettext('Could not export'))
  }
  finally {
    isExporting.value = false
  }
}
</script>

<template>
  <APopover v-model:open="isOpen" trigger="click" placement="bottomRight">
    <template #content>
      <div class="w-64">
        <div class="mb-1 text-xs text-gray-500 dark:text-gray-400">
          {{ $gettext('Format') }}
        </div>
        <ASelect v-model:value="format" :options="formats" size="small" class="mb-3 w-full" />
        <div class="mb-1 text-xs text-gray-500 dark:text-gray-400">
          {{ $gettext('Rows') }}
        </div>
        <ASelect v-model:value="limit" :options="limits" size="small" class="mb-2 w-full" />
        <div class="mb-3 text-xs text-gray-500 dark:text-gray-400">
          {{ kind === 'events' && sort
            ? $gettext('The stored requests the filters match, in the order of the table.')
            : $gettext('The stored rows the filters match, newest first.') }}
          {{ filtersNote }}
        </div>
        <AButton type="primary" size="small" block :loading="isExporting" @click="download">
          <template #icon>
            <DownloadOutlined />
          </template>
          {{ $gettext('Download') }}
        </AButton>
      </div>
    </template>
    <AButton size="small" :title="$gettext('Export')">
      <template #icon>
        <DownloadOutlined />
      </template>
      {{ $gettext('Export') }}
    </AButton>
  </APopover>
</template>
