<script setup lang="tsx">
import type { CustomRenderArgs, StdTableColumn } from '@uozi-admin/curd'
import type { BlocklistSource } from '@/api/blocklist'
import { StdCurd } from '@uozi-admin/curd'
import { Tag, Tooltip } from 'antdv-next'
import blocklistSource, { refreshBlocklistSource } from '@/api/blocklist'
import GeneratedInclude, { formatInterval, RefreshResult } from '@/components/GeneratedInclude'
import { useReadOnly } from '@/composables/useReadOnly'
import { blocklistKindLabel, loadBlocklistKinds } from './blocklists'
import ApplyBlocklistModal from './components/ApplyBlocklistModal.vue'
import BlocklistSourceEditor from './components/BlocklistSourceEditor.vue'

const { isReadOnly, curdProps } = useReadOnly()

const { message } = useGlobalApp()
const refreshingStates = ref<Record<number, boolean>>({})
const curdRef = useTemplateRef<{ refresh: () => void }>('curd')
const isApplyModalOpen = ref(false)
const applyingSource = ref<BlocklistSource | null>(null)

function openApplyModal(record: BlocklistSource) {
  applyingSource.value = record
  isApplyModalOpen.value = true
}

function handleApplied() {
  curdRef.value?.refresh()
}

onMounted(() => {
  loadBlocklistKinds(true)
})

async function handleRefresh(record: BlocklistSource) {
  if (!record.id)
    return
  refreshingStates.value[record.id] = true
  try {
    const refreshed = await refreshBlocklistSource(record.id)
    if (refreshed.last_status === 'ok')
      message.success(refreshed.last_message || $gettext('Refreshed'))
    else
      message.error(refreshed.last_message || $gettext('Refresh failed'))
    curdRef.value?.refresh()
  }
  catch {
    // The request layer shows the error.
  }
  finally {
    refreshingStates.value[record.id] = false
  }
}

const columns: StdTableColumn[] = [
  {
    title: () => $gettext('Name'),
    dataIndex: 'name',
    sorter: true,
    pure: true,
    search: true,
    edit: {
      type: 'input',
      formItem: {
        required: true,
      },
    },
  },
  {
    title: () => $gettext('Source Type'),
    dataIndex: 'kind',
    customRender: ({ text }: CustomRenderArgs) => blocklistKindLabel(text as string),
    edit: {
      type: (context: { formData: BlocklistSource }) => {
        if (context.formData.enabled === undefined)
          context.formData.enabled = true
        return <BlocklistSourceEditor v-model={context.formData} />
      },
      formItem: {
        hiddenLabelInEdit: true,
      },
    },
    pure: true,
  },
  {
    title: () => $gettext('Configuration'),
    dataIndex: 'config',
    hiddenInTable: true,
    hiddenInEdit: true,
  },
  {
    title: () => $gettext('Refresh Interval'),
    dataIndex: 'refresh_seconds',
    customRender: ({ text }: CustomRenderArgs) => formatInterval(text as number),
    hiddenInEdit: true,
    pure: true,
  },
  {
    title: () => $gettext('Entries'),
    dataIndex: 'entry_count',
    hiddenInEdit: true,
    pure: true,
  },
  {
    title: () => $gettext('Last Result'),
    dataIndex: 'last_status',
    customRender: ({ record }: CustomRenderArgs) => {
      const source = record as BlocklistSource
      return <RefreshResult status={source.last_status} message={source.last_message} lastRunAt={source.last_run_at} />
    },
    hiddenInEdit: true,
    pure: true,
  },
  {
    title: () => $gettext('Include'),
    dataIndex: 'include',
    customRender: ({ record }: CustomRenderArgs) => {
      const source = record as BlocklistSource
      return <GeneratedInclude include={source.include} path={source.path} />
    },
    hiddenInEdit: true,
    pure: true,
  },
  {
    title: () => $gettext('Used By'),
    dataIndex: 'used_by',
    customRender: ({ record }: CustomRenderArgs) => {
      const source = record as BlocklistSource
      const usedBy = source.used_by ?? []
      if (usedBy.length === 0)
        return <span class="text-gray-400 dark:text-gray-500">{$gettext('Not used')}</span>
      return (
        <Tooltip title={usedBy.join(', ')}>
          <Tag
            color="blue"
            class="cursor-pointer"
            onClick={() => openApplyModal(source)}
          >
            {$ngettext('%{count} site', '%{count} sites', usedBy.length, {
              count: String(usedBy.length),
            })}
          </Tag>
        </Tooltip>
      )
    },
    hiddenInEdit: true,
    pure: true,
  },
  {
    title: () => $gettext('Status'),
    dataIndex: 'enabled',
    customRender: ({ text }: CustomRenderArgs) => {
      return text
        ? <Tag color="green">{$gettext('Enabled')}</Tag>
        : <Tag color="red">{$gettext('Disabled')}</Tag>
    },
    edit: {
      type: 'switch',
    },
    search: {
      type: 'select',
      select: {
        options: [
          {
            label: $gettext('Enabled'),
            value: 1,
          },
          {
            label: $gettext('Disabled'),
            value: 0,
          },
        ],
      },
    },
    sorter: true,
    pure: true,
  },
  {
    title: () => $gettext('Actions'),
    dataIndex: 'actions',
    fixed: 'right',
  },
]
</script>

<template>
  <div>
    <AAlert
      class="mb-4"
      type="info"
      show-icon
      :message="$gettext('Blocklist sources fetch lists of addresses to deny from plugins and write them as deny rules to a file of their own. Apply a source to sites directly or add its include line to a server or location block.')"
    />
    <StdCurd
      v-bind="curdProps"
      ref="curd"
      :title="$gettext('Blocklists')"
      :columns="columns"
      :api="blocklistSource"
      disable-export
    >
      <template #beforeActions="{ record }">
        <AButton
          v-if="!isReadOnly"
          type="link"
          size="small"
          @click="openApplyModal(record as BlocklistSource)"
        >
          {{ $gettext('Apply to Sites') }}
        </AButton>
        <AButton
          v-if="!isReadOnly"
          type="link"
          size="small"
          :loading="refreshingStates[record.id] || false"
          @click="handleRefresh(record as BlocklistSource)"
        >
          {{ $gettext('Refresh Now') }}
        </AButton>
      </template>
    </StdCurd>
    <ApplyBlocklistModal
      v-model:open="isApplyModalOpen"
      :source="applyingSource"
      @applied="handleApplied"
    />
  </div>
</template>
