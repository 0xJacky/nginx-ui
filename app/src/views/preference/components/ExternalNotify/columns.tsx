import type { CustomRenderArgs, StdTableColumn } from '@uozi-admin/curd'
import type { ExternalNotify } from '@/api/external_notify'
import { datetimeRender, maskRender } from '@uozi-admin/curd'
import gettext from '@/gettext'
import { translatePluginText } from '@/plugin/text'
import EnabledSwitch from './EnabledSwitch.vue'
import ExternalNotifyEditor from './ExternalNotifyEditor.vue'
import configMap from './index'
import LevelSelect from './LevelSelect.vue'
import { pluginChannels } from './pluginChannels'

const languageAvailable = gettext.available

// Built-in types followed by what the plugins offer. The names come from
// gettext, so the mask is rebuilt in place when the language or a translation
// catalog changes, and the table follows it.
const configTypeMask = reactive<Record<string, string>>({})

function rebuildConfigTypeMask() {
  const next = Object.keys(configMap).reduce((acc, key) => {
    acc[key] = configMap[key].name()
    return acc
  }, {} as Record<string, string>)
  for (const channel of pluginChannels.value)
    next[channel.type] = translatePluginText(channel.name)
  for (const key of Object.keys(configTypeMask))
    delete configTypeMask[key]
  Object.assign(configTypeMask, next)
}

watch([
  pluginChannels,
  () => gettext.current,
  () => gettext.translations[gettext.current],
], rebuildConfigTypeMask, { immediate: true })

const columns: StdTableColumn[] = [
  {
    dataIndex: 'index',
    title: () => $gettext('Index'),
    customRender: ({ record }: CustomRenderArgs<ExternalNotify>) => record.id,
    width: 80,
  },
  {
    dataIndex: 'type',
    title: () => $gettext('Type'),
    customRender: maskRender(configTypeMask),
    edit: {
      type: 'select',
      select: {
        mask: configTypeMask,
      },
      formItem: {
        required: true,
      },
    },
  },
  {
    dataIndex: 'description',
    title: () => $gettext('Description'),
    edit: {
      type: 'input',
    },
  },
  {
    dataIndex: 'language',
    title: () => $gettext('Language'),
    customRender: maskRender(languageAvailable),
    edit: {
      type: 'select',
      select: {
        mask: languageAvailable,
      },
      formItem: {
        required: true,
      },
    },
  },
  {
    dataIndex: 'levels',
    title: () => $gettext('Level'),
    hiddenInTable: true,
    edit: {
      type: ({ formData }: { formData: ExternalNotify }) => (
        <LevelSelect v-model:value={formData.levels} />
      ),
    },
  },
  {
    dataIndex: 'enabled',
    title: () => $gettext('Enabled'),
    customRender: ({ record }: { record: ExternalNotify }) => (
      <EnabledSwitch v-model:enabled={record.enabled} record={record} />
    ),
    edit: {
      type: 'switch',
    },
    width: 100,
  },
  {
    dataIndex: 'config',
    title: () => $gettext('Config'),
    edit: {
      type: (context: { formData: ExternalNotify }) => {
        if (!context.formData.type) {
          return <div />
        }

        if (!context.formData.config) {
          context.formData.config = {}
        }
        return (
          <ExternalNotifyEditor v-model={context.formData.config} type={context.formData.type} />
        )
      },
      formItem: {
        hiddenLabelInEdit: true,
      },
    },
    hiddenInTable: true,
  },
  {
    dataIndex: 'created_at',
    title: () => $gettext('Created at'),
    customRender: datetimeRender,
  },
  {
    dataIndex: 'actions',
    title: () => $gettext('Actions'),
  },
]

export default columns
