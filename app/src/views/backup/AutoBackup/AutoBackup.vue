<script setup lang="tsx">
import type { CustomRenderArgs, StdTableColumn } from '@uozi-admin/curd'
import type { AutoBackup } from '@/api/backup'
import { datetimeRender, StdCurd } from '@uozi-admin/curd'
import { FormItem, Input, Tag } from 'antdv-next'
import { autoBackup, runAutoBackup } from '@/api/backup'
import { useReadOnly } from '@/composables/useReadOnly'
import { localizeRemovedMessage } from '@/lib/helper/removedMessage'
import { translatePluginText } from '@/plugin/text'
import { CronEditor, StorageConfigEditor, StoredBackups } from './components'
import { isPluginStorageType, loadPluginBackends, pluginBackends, storageTypeLabel } from './pluginStorage'

const { isReadOnly, curdProps } = useReadOnly()

const { message } = useGlobalApp()
const curd = useTemplateRef('curd')
const runningStates = ref<Record<number, boolean>>({})

// The task whose stored backups are shown.
const storedBackupsRecord = ref<AutoBackup>()
const storedBackupsOpen = ref(false)

function showStoredBackups(record: AutoBackup) {
  storedBackupsRecord.value = record
  storedBackupsOpen.value = true
}

onMounted(() => loadPluginBackends(true))

// Reactive, so the plugin backends appear once they are loaded.
const storageTypeSearchOptions = computed(() => [
  {
    label: $gettext('Local'),
    value: 'local',
  },
  {
    label: $gettext('S3'),
    value: 's3',
  },
  ...pluginBackends.value.map(backend => ({
    label: translatePluginText(backend.name),
    value: backend.type,
  })),
])

function getErrorMessage(error: unknown) {
  if (typeof error === 'object' && error !== null && 'message' in error && typeof error.message === 'string')
    return error.message

  return ''
}

async function handleRunAutoBackup(record: AutoBackup) {
  if (!record.id)
    return

  runningStates.value[record.id] = true
  try {
    await runAutoBackup(record.id)
    message.success($gettext('Backup completed successfully'))
    curd.value?.refresh()
  }
  catch (error) {
    message.error(getErrorMessage(error) || $gettext('Failed to run backup'))
  }
  finally {
    runningStates.value[record.id] = false
  }
}

const columns: StdTableColumn[] = [
  {
    title: () => $gettext('Name'),
    dataIndex: 'name',
    sorter: true,
    pure: true,
    edit: {
      type: 'input',
      formItem: {
        required: true,
      },
    },
    search: true,
  },
  {
    title: () => $gettext('Backup Type'),
    dataIndex: 'backup_type',
    customRender: ({ text, record }: CustomRenderArgs) => {
      const typeMap = {
        nginx_and_nginx_ui: $gettext('Nginx and Nginx UI Config'),
        custom_dir: $gettext('Custom Directory'),
      }
      const type = typeMap[text as keyof typeof typeMap] || text
      if (!record.omit_credentials)
        return type

      return (
        <div>
          {type}
          <div class="mt-1">
            <Tag>{$gettext('Without credentials')}</Tag>
          </div>
        </div>
      )
    },
    edit: {
      type: 'select',
      formItem: {
        required: true,
      },
      select: {
        options: [
          {
            label: $gettext('Nginx and Nginx UI Config'),
            value: 'nginx_and_nginx_ui',
          },
          {
            label: $gettext('Custom Directory'),
            value: 'custom_dir',
          },
        ],
      },
    },
    search: true,
    sorter: true,
    pure: true,
  },
  {
    title: () => $gettext('Backup Path'),
    dataIndex: 'backup_path',
    edit: {
      type: (context: { formData: AutoBackup }) => {
        if (context.formData.backup_type !== 'custom_dir')
          return <div />

        return (
          <FormItem class="mb-0" required={true} label={$gettext('Backup Path')}>
            <Input v-model:value={context.formData.backup_path} />
          </FormItem>
        )
      },
      formItem: {
        hiddenLabelInEdit: true,
      },
    },
    hiddenInTable: true,
  },
  {
    title: () => $gettext('Storage Type'),
    dataIndex: 'storage_type',
    customRender: ({ text }: CustomRenderArgs) => storageTypeLabel(text as string),
    search: {
      type: 'select',
      select: {
        get options() {
          return storageTypeSearchOptions.value
        },
      },
    },
    sorter: true,
    pure: true,
  },
  {
    title: () => $gettext('Storage Configuration'),
    dataIndex: 'storage_type',
    edit: {
      type: (context: { formData: AutoBackup, column: StdTableColumn<AutoBackup>, config: Record<string, unknown>, mode: 'add' | 'edit' }) => {
        if (!context.formData.storage_type) {
          context.formData.storage_type = 'local'
        }
        return (
          <div>
            <div class="font-500 mb-4">{$gettext('Storage Configuration')}</div>
            <StorageConfigEditor v-model={context.formData} />
          </div>
        )
      },
      formItem: {
        hiddenLabelInEdit: true,
      },
    },
    hiddenInTable: true,
  },
  {
    title: () => $gettext('Schedule'),
    dataIndex: 'cron_expression',
    customRender: ({ text }: CustomRenderArgs) => {
      if (!text)
        return ''

      // Parse and display human-readable format
      const parts = text.trim().split(/\s+/)
      if (parts.length !== 5)
        return text

      const [minute, hour, dayOfMonth, month, dayOfWeek] = parts
      const timeStr = `${hour.padStart(2, '0')}:${minute.padStart(2, '0')}`

      if (dayOfMonth === '*' && month === '*' && dayOfWeek === '*') {
        return $gettext('Daily at %{time}', { time: timeStr })
      }

      if (dayOfMonth === '*' && month === '*' && dayOfWeek !== '*') {
        const weekDays = [
          'Sunday',
          'Monday',
          'Tuesday',
          'Wednesday',
          'Thursday',
          'Friday',
          'Saturday',
        ]
        const dayName = weekDays[Number.parseInt(dayOfWeek)] || 'Sunday'
        return $gettext('Weekly on %{day} at %{time}', {
          day: $gettext(dayName),
          time: timeStr,
        })
      }

      if (dayOfMonth !== '*' && month === '*' && dayOfWeek === '*') {
        return $gettext('Monthly on day %{day} at %{time}', { day: dayOfMonth, time: timeStr })
      }

      return text
    },
    edit: {
      type: (context: { formData: AutoBackup, column: StdTableColumn<AutoBackup>, config: Record<string, unknown>, mode: 'add' | 'edit' }) => {
        if (!context.formData.cron_expression) {
          context.formData.cron_expression = '0 0 * * *'
        }
        return (
          <CronEditor v-model={context.formData.cron_expression} />
        )
      },
      formItem: {
        hiddenLabelInEdit: true,
      },
    },
    sorter: true,
    pure: true,
  },
  {
    title: () => $gettext('Backups to Keep'),
    dataIndex: 'retention_count',
    customRender: ({ text }: CustomRenderArgs) => {
      return text > 0
        ? text
        : $gettext('All')
    },
    edit: {
      type: 'inputNumber',
      inputNumber: {
        min: 0,
        precision: 0,
        defaultValue: 0,
      },
      formItem: {
        label: () => $gettext('Backups to Keep (0 keeps all)'),
      },
    },
    pure: true,
  },
  {
    title: () => $gettext('Omit Credentials'),
    dataIndex: 'omit_credentials',
    edit: {
      type: 'switch',
      formItem: {
        extra: () => $gettext('Leave the node secret, the encryption key, the session secret and the node addresses of this installation out of the backups. Restoring one keeps the current values. This is turned on when a service token creates the task or changes what it saves or where.'),
      },
    },
    hiddenInTable: true,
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
    title: () => $gettext('Last Backup Time'),
    dataIndex: 'last_backup_time',
    customRender: datetimeRender,
    sorter: true,
    pure: true,
  },
  {
    title: () => $gettext('Last Backup Status'),
    dataIndex: 'last_backup_status',
    customRender: ({ text, record }: CustomRenderArgs) => {
      const statusMap = {
        pending: {
          color: 'orange',
          text: $gettext('Pending'),
        },
        success: {
          color: 'green',
          text: $gettext('Success'),
        },
        failed: {
          color: 'red',
          text: $gettext('Failed'),
        },
      }
      const status = statusMap[text as keyof typeof statusMap]
      const statusTag = status
        ? <Tag color={status.color}>{status.text}</Tag>
        : text

      // Show error message below failed status
      if (text === 'failed' && record.last_backup_error) {
        return (
          <div>
            {statusTag}
            <div class="text-red-500 text-xs mt-1 max-w-xs break-words">
              {localizeRemovedMessage(record.last_backup_error)}
            </div>
          </div>
        )
      }

      return statusTag
    },
    search: {
      type: 'select',
      select: {
        options: [
          {
            label: $gettext('Pending'),
            value: 'pending',
          },
          {
            label: $gettext('Success'),
            value: 'success',
          },
          {
            label: $gettext('Failed'),
            value: 'failed',
          },
        ],
      },
    },
    sorter: true,
    pure: true,
  },
  {
    title: () => $gettext('Created at'),
    dataIndex: 'created_at',
    customRender: datetimeRender,
    sorter: true,
    pure: true,
  },
  {
    title: () => $gettext('Updated at'),
    dataIndex: 'updated_at',
    customRender: datetimeRender,
    sorter: true,
    pure: true,
  },
  {
    title: () => $gettext('S3 Endpoint'),
    dataIndex: 's3_endpoint',
    hiddenInTable: true,
    hiddenInEdit: true,
  },
  {
    title: () => $gettext('S3 Access Key ID'),
    dataIndex: 's3_access_key_id',
    hiddenInTable: true,
    hiddenInEdit: true,
  },
  {
    title: () => $gettext('S3 Secret Access Key'),
    dataIndex: 's3_secret_access_key',
    hiddenInTable: true,
    hiddenInEdit: true,
  },
  {
    title: () => $gettext('S3 Bucket'),
    dataIndex: 's3_bucket',
    hiddenInTable: true,
    hiddenInEdit: true,
  },
  {
    title: () => $gettext('S3 Region'),
    dataIndex: 's3_region',
    hiddenInTable: true,
    hiddenInEdit: true,
  },
  {
    title: () => $gettext('Storage Configuration'),
    dataIndex: 'storage_config',
    hiddenInTable: true,
    hiddenInEdit: true,
  },
  {
    title: () => $gettext('Actions'),
    dataIndex: 'actions',
    fixed: 'right',
  },
]
</script>

<template>
  <StdCurd
    v-bind="curdProps"
    ref="curd"
    :title="$gettext('Auto Backup')"
    :columns="columns"
    :api="autoBackup"
    disable-export
  >
    <template #beforeActions="{ record }">
      <AButton
        v-if="!isReadOnly"
        type="link"
        size="small"
        :loading="runningStates[record.id] || false"
        @click="handleRunAutoBackup(record as AutoBackup)"
      >
        {{ $gettext('Backup Now') }}
      </AButton>
      <AButton
        v-if="!isReadOnly && isPluginStorageType(record.storage_type)"
        type="link"
        size="small"
        @click="showStoredBackups(record as AutoBackup)"
      >
        {{ $gettext('Stored Backups') }}
      </AButton>
    </template>
  </StdCurd>

  <StoredBackups
    v-model:open="storedBackupsOpen"
    :record="storedBackupsRecord"
  />
</template>

<style lang="less">

</style>
