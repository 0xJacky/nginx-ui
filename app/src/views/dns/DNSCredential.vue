<script setup lang="tsx">
import type { CustomRenderArgs, StdTableColumn } from '@uozi-admin/curd'
import type { DnsCredential } from '@/api/dns_credential'
import { datetimeRender, StdCurd } from '@uozi-admin/curd'
import { message } from 'antdv-next'
import auto_cert from '@/api/auto_cert'
import dns_credential from '@/api/dns_credential'
import { useReadOnly } from '@/composables/useReadOnly'
import { normalizeProviderCode } from '@/constants/dns_providers'
import { translatePluginText } from '@/plugin/text'
import DNSChallenge from './components/DNSChallenge.vue'
import DnsCredentialForm from './components/DnsCredentialForm.vue'

const { curdProps } = useReadOnly()
const { modal } = useGlobalApp()

const refCurd = useTemplateRef('refCurd')

const editorVisible = ref(false)
const editorSaving = ref(false)
const editorData = ref<DnsCredential>({} as DnsCredential)
const originalProviderCode = ref('')
const originalPluginID = ref('')

function ensureConfiguration(target: DnsCredential) {
  if (!target.configuration) {
    target.configuration = {
      credentials: {},
      additional: {},
    }
    return
  }

  target.configuration.credentials ??= {}
  target.configuration.additional ??= {}
}

async function openEditModal(record: DnsCredential) {
  try {
    const detail = await dns_credential.getItem(record.id)
    editorData.value = { ...detail }
    originalProviderCode.value = normalizeProviderCode(detail.provider_code || detail.code)
    originalPluginID.value = detail.plugin_id ?? ''
  }
  catch {
    message.error($gettext('Failed to load DNS credential'))
    return
  }

  ensureConfiguration(editorData.value)
  editorVisible.value = true
}

function closeEditorModal() {
  if (editorSaving.value)
    return

  editorVisible.value = false
}

async function saveEditorModal() {
  const name = editorData.value.name?.trim()
  if (!name) {
    message.error($gettext('Name cannot be empty'))
    return
  }

  if (!editorData.value.code) {
    message.error($gettext('Please select DNS provider'))
    return
  }

  ensureConfiguration(editorData.value)

  editorSaving.value = true
  try {
    const payload = {
      ...editorData.value,
      name,
    }
    const code = normalizeProviderCode(editorData.value.code)
    if (code === originalProviderCode.value) {
      const providers = await auto_cert.get_dns_providers()
      const provider = providers.find(item => normalizeProviderCode(item.code) === code)
      const currentPluginID = provider?.plugin_id ?? ''
      if (provider && currentPluginID !== originalPluginID.value) {
        modal.confirm({
          title: $gettext('Confirm DNS provider ownership change'),
          content: $gettext('The provider is now owned by %{owner}. Confirming allows it to use the credentials stored here.', {
            owner: currentPluginID || $gettext('the built-in provider'),
          }),
          okText: $gettext('Confirm'),
          cancelText: $gettext('Cancel'),
          async onOk() {
            try {
              await submitEditorModal({ ...payload, confirmed_plugin_id: currentPluginID })
            }
            catch (error) {
              message.error(error instanceof Error
                ? error.message
                : $gettext('Server error'))
              throw error
            }
          },
        })
        return
      }
    }
    await submitEditorModal(payload)
  }
  // eslint-disable-next-line ts/no-explicit-any
  catch (error: any) {
    message.error(error?.message ?? $gettext('Server error'))
  }
  finally {
    editorSaving.value = false
  }
}

async function submitEditorModal(payload: DnsCredential & { confirmed_plugin_id?: string }) {
  editorSaving.value = true
  try {
    await dns_credential.updateItem(editorData.value.id, payload)
    message.success($gettext('Save successfully'))
    editorVisible.value = false
    refCurd.value?.refresh()
  }
  finally {
    editorSaving.value = false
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
    },
    search: true,
  },
  {
    title: () => $gettext('Provider'),
    dataIndex: 'provider_code',
    customRender: ({ record }: CustomRenderArgs) => {
      return translatePluginText(record.provider)
    },
    sorter: true,
    pure: true,
    search: {
      type: 'select',
      select: {
        remote: {
          valueKey: 'code',
          labelKey: 'name',
          api: async () => {
            const providers = await auto_cert.get_dns_providers()
            return {
              // Translate the label only; the selection value stays the raw code.
              data: providers.map(provider => ({
                ...provider,
                name: translatePluginText(provider.name),
              })),
            }
          },
        },
        showSearch: true,
        filterOption: (input, option) => {
          return option?.label?.toLowerCase().includes(input.toLowerCase()) ?? false
        },
      },
    },
  },
  {
    title: () => $gettext('Configuration'),
    dataIndex: 'code',
    edit: {
      type: (context: { formData: DnsCredential }) => {
        return <DNSChallenge v-model:data={context.formData} />
      },
      formItem: {
        hiddenLabelInEdit: true,
      },
    },
    hiddenInTable: true,
    hiddenInDetail: true,
  },
  {
    title: () => $gettext('Updated at'),
    dataIndex: 'updated_at',
    customRender: datetimeRender,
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
  <StdCurd
    v-bind="curdProps"
    ref="refCurd"
    :title="$gettext('DNS Credentials')"
    :api="dns_credential"
    :columns="columns"
    disable-router-query
    disable-export
    @edit-item="openEditModal"
  >
    <template #beforeForm>
      <AAlert
        class="mb-4"
        type="info"
        show-icon
        :title="$gettext('Note')"
      >
        <template #description>
          <p class="m-0">
            {{ $gettext('Please fill in the API authentication credentials provided by your DNS provider.') }}
          </p>
        </template>
      </AAlert>
    </template>
  </StdCurd>

  <AModal
    :open="editorVisible"
    :title="$gettext('Modify DNS Credential')"
    :closable="!editorSaving"
    :mask-closable="!editorSaving"
    :confirm-loading="editorSaving"
    :footer="null"
    width="680"
    @cancel="closeEditorModal"
  >
    <DnsCredentialForm v-model:data="editorData" />

    <div class="flex justify-end gap-2">
      <AButton :disabled="editorSaving" @click="closeEditorModal">
        {{ $gettext('Close') }}
      </AButton>
      <AButton type="primary" :loading="editorSaving" @click="saveEditorModal">
        {{ $gettext('Save') }}
      </AButton>
    </div>
  </AModal>
</template>

<style lang="less" scoped>

</style>
