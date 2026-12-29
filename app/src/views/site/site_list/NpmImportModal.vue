<script setup lang="ts">
import type { TableColumnType } from 'antdv-next'
import type { NpmImportItem, NpmImportWarning } from '@/api/npm_import'
import { InboxOutlined } from '@antdv-next/icons'
import npmImport from '@/api/npm_import'
import { translateError } from '@/lib/http/error'

const emit = defineEmits<{
  imported: []
}>()

const open = defineModel<boolean>('open', { default: false })

const file = shallowRef<File>()
const items = ref<NpmImportItem[]>([])
const selectedIds = ref<string[]>([])
const isLoading = ref(false)
// By item id: '' after an import, otherwise what went wrong.
const outcomes = ref<Record<string, string>>({})
const isDone = computed(() => Object.keys(outcomes.value).length > 0)

const columns = computed<TableColumnType<NpmImportItem>[]>(() => [
  {
    title: $gettext('Name'),
    key: 'name',
  },
  {
    title: $gettext('Target'),
    dataIndex: 'target',
    key: 'target',
  },
  {
    title: $gettext('Notes'),
    key: 'notes',
  },
])

const rowSelection = computed(() => isDone.value
  ? undefined
  : {
      selectedRowKeys: selectedIds.value,
      onChange: (keys: (string | number | bigint)[]) => {
        selectedIds.value = keys.map(String)
      },
      getCheckboxProps: (record: NpmImportItem) => ({ disabled: !!record.problem }),
    })

function warningText(warning: NpmImportWarning) {
  switch (warning) {
    case 'https':
      return $gettext('Used a certificate. Turn on HTTPS after the import.')
    case 'block_exploits':
      return $gettext('"Block Common Exploits" is not carried over.')
    case 'caching':
      return $gettext('"Cache Assets" is not carried over.')
    case 'advanced':
      return $gettext('Has custom configuration. Check the paths in it.')
    case 'access_missing':
      return $gettext('Its access list is missing, so it refuses every request.')
  }
}

function problemText(problem: NpmImportItem['problem']) {
  return problem === 'exists'
    ? $gettext('A configuration with this name already exists')
    : $gettext('Cannot be converted: a value is missing or not valid')
}

function reset() {
  file.value = undefined
  items.value = []
  selectedIds.value = []
  outcomes.value = {}
}

watch(open, isOpen => {
  if (isOpen)
    reset()
})

// The upload component must not send the file itself.
function choose(chosen: File) {
  preview(chosen)
  return false
}

async function preview(chosen: File) {
  isLoading.value = true
  try {
    const { data } = await npmImport.preview(chosen)
    file.value = chosen
    items.value = data
    selectedIds.value = data.filter(item => !item.problem && item.enabled).map(item => item.id)
  }
  catch {
    // The request layer shows the error.
  }
  finally {
    isLoading.value = false
  }
}

async function run() {
  if (!file.value)
    return
  isLoading.value = true
  try {
    const { data } = await npmImport.run(file.value, selectedIds.value)
    const entries = await Promise.all(data.map(async result => [
      result.id,
      result.error
        ? (await translateError(result.error)) || result.error.message
        : '',
    ]))
    outcomes.value = Object.fromEntries(entries)
    emit('imported')
  }
  catch {
    // The request layer shows the error.
  }
  finally {
    isLoading.value = false
  }
}
</script>

<template>
  <AModal
    v-model:open="open"
    :title="$gettext('Import from Nginx Proxy Manager')"
    :width="900"
    destroy-on-hidden
  >
    <ASpin :spinning="isLoading">
      <template v-if="!file">
        <p>
          {{ $gettext('Choose the database.sqlite file from the data directory of Nginx Proxy Manager. You see what it becomes before anything is written.') }}
        </p>
        <AUploadDragger
          accept=".sqlite,.db"
          :show-upload-list="false"
          :before-upload="choose"
          data-testid="npm-import-file"
        >
          <p class="text-3xl">
            <InboxOutlined />
          </p>
          <p>{{ $gettext('Click or drag the file here') }}</p>
        </AUploadDragger>
      </template>
      <template v-else>
        <AAlert
          class="mb-4"
          type="info"
          show-icon
          :title="$gettext('Everything is imported disabled and with plain HTTP. Certificates are not part of the database. Enable a site when Nginx Proxy Manager no longer uses the ports.')"
        />
        <ATable
          :columns="columns"
          :data-source="items"
          :row-selection="rowSelection"
          row-key="id"
          size="small"
          :pagination="items.length > 10 ? { pageSize: 10 } : false"
          :scroll="{ x: 700 }"
          data-testid="npm-import-items"
        >
          <template #bodyCell="{ column, record }">
            <template v-if="column.key === 'name'">
              <div>
                {{ record.name || record.id }}
              </div>
              <div
                v-if="record.domains.length > 1"
                class="text-xs text-gray-500 dark:text-gray-400"
              >
                {{ record.domains.join(', ') }}
              </div>
            </template>
            <template v-else-if="column.key === 'notes'">
              <ATag
                v-if="outcomes[record.id] === ''"
                color="success"
              >
                {{ $gettext('Imported') }}
              </ATag>
              <span
                v-else-if="outcomes[record.id]"
                class="text-red-500"
              >{{ outcomes[record.id] }}</span>
              <span
                v-else-if="record.problem"
                class="text-red-500"
              >{{ problemText(record.problem) }}</span>
              <div
                v-for="warning in record.problem ? [] : record.warnings"
                :key="warning"
                class="text-xs text-gray-500 dark:text-gray-400"
              >
                {{ warningText(warning) }}
              </div>
            </template>
          </template>
          <template #expandedRowRender="{ record }">
            <pre class="m-0 overflow-auto text-xs">{{ record.content || record.id }}</pre>
          </template>
        </ATable>
      </template>
    </ASpin>
    <template #footer>
      <AButton @click="open = false">
        {{ isDone ? $gettext('Close') : $gettext('Cancel') }}
      </AButton>
      <AButton
        v-if="file && !isDone"
        type="primary"
        :loading="isLoading"
        :disabled="selectedIds.length === 0"
        data-testid="npm-import-run"
        @click="run"
      >
        {{ $gettext('Import %{count} selected', { count: String(selectedIds.length) }) }}
      </AButton>
    </template>
  </AModal>
</template>
