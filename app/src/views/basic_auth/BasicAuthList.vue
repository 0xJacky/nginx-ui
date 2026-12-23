<script setup lang="ts">
import type { TableColumnsType } from 'antdv-next'
import type { BasicAuthFile } from '@/api/basic_auth'
import { PlusOutlined, ReloadOutlined } from '@antdv-next/icons'
import { message } from 'antdv-next'
import basicAuth from '@/api/basic_auth'
import { usersOf } from '@/components/BasicAuth/options'
import { useReadOnly } from '@/composables/useReadOnly'
import { formatDateTime } from '@/lib/helper'
import BasicAuthEditor from './components/BasicAuthEditor.vue'

const { modal } = App.useApp()
const { isReadOnly } = useReadOnly()

const files = ref<BasicAuthFile[]>([])
const isLoading = ref(false)
const isEditorOpen = ref(false)
const editing = ref<BasicAuthFile>()

const columns = computed<TableColumnsType<BasicAuthFile>>(() => [
  {
    title: () => $gettext('Name'),
    key: 'name',
    width: 240,
  },
  {
    title: () => $gettext('Users'),
    key: 'users',
  },
  {
    title: () => $gettext('Used By'),
    key: 'used_by',
    width: 220,
  },
  {
    title: () => $gettext('Updated at'),
    key: 'updated_at',
    width: 170,
  },
  ...(isReadOnly.value
    ? []
    : [
        {
          title: () => $gettext('Actions'),
          key: 'actions',
          width: 140,
          fixed: 'right' as const,
        },
      ]),
])

async function loadData() {
  isLoading.value = true
  try {
    files.value = (await basicAuth.getAll()).data ?? []
  }
  finally {
    isLoading.value = false
  }
}

onMounted(loadData)

function openEditor(file?: BasicAuthFile) {
  editing.value = file
  isEditorOpen.value = true
}

function confirmDelete(file: BasicAuthFile) {
  // Nginx answers 403 to every visitor when the file is missing, so a file in
  // use is never deleted; the backend refuses it too.
  if (file.references.length > 0) {
    const { sites, files: configFiles } = usersOf(file.references)
    modal.warning({
      title: $gettext('Password file %{name} is still in use', { name: file.name }),
      content: $gettext('Used by %{sites}. Turn off the password protection there or choose another file first.', {
        sites: [
          ...sites,
          ...configFiles,
        ].join(', '),
      }),
      okText: $gettext('OK'),
    })
    return
  }

  modal.confirm({
    title: $gettext('Delete password file %{name}?', { name: file.name }),
    content: $gettext('%{path} and its users will be removed.', { path: file.path }),
    okText: $gettext('Delete'),
    okButtonProps: { danger: true },
    cancelText: $gettext('Cancel'),
    async onOk() {
      await basicAuth.deleteItem(file.id)
      message.success($gettext('Password file %{name} deleted', { name: file.name }))
      await loadData()
    },
  })
}
</script>

<template>
  <ACard :title="$gettext('Password Files')">
    <template #extra>
      <ASpace>
        <AButton
          :loading="isLoading"
          :aria-label="$gettext('Reload')"
          @click="loadData"
        >
          <template #icon>
            <ReloadOutlined />
          </template>
        </AButton>
        <AButton
          v-if="!isReadOnly"
          type="primary"
          data-testid="basic-auth-create"
          @click="openEditor()"
        >
          <template #icon>
            <PlusOutlined />
          </template>
          {{ $gettext('Create Password File') }}
        </AButton>
      </ASpace>
    </template>

    <p class="mt-0 mb-4 text-gray-500 dark:text-gray-400">
      {{ $gettext('A password file holds the users that may sign in to a site with basic authentication. Choose it for a server or a location in the site editor. Password files you created yourself are not listed and never changed.') }}
    </p>

    <ATable
      :columns="columns"
      :data-source="files"
      :loading="isLoading"
      :pagination="false"
      :scroll="{ x: 900 }"
      row-key="id"
      data-testid="basic-auth-table"
    >
      <template #bodyCell="{ column, record }">
        <template v-if="column.key === 'name'">
          <div class="flex flex-col">
            <span class="font-medium">
              {{ record.name }}
              <ATooltip
                v-if="record.missing"
                :title="$gettext('The file is missing, so Nginx denies every visitor of the sites that use it. Adding a user creates it again.')"
              >
                <ATag color="red" :bordered="false" class="ml-1">
                  {{ $gettext('Missing') }}
                </ATag>
              </ATooltip>
            </span>
            <span class="font-mono text-xs text-gray-500 dark:text-gray-400">{{ record.path }}</span>
          </div>
        </template>

        <template v-else-if="column.key === 'users'">
          <div class="flex flex-wrap gap-1">
            <ATag
              v-for="user in record.users.slice(0, 8)"
              :key="user"
              :bordered="false"
            >
              {{ user }}
            </ATag>
            <ATag v-if="record.users.length > 8" :bordered="false">
              {{ $gettext('+%{count} more', { count: String(record.users.length - 8) }) }}
            </ATag>
            <span v-if="record.users.length === 0" class="text-gray-500 dark:text-gray-400">
              {{ $gettext('No users, nobody can sign in') }}
            </span>
          </div>
        </template>

        <template v-else-if="column.key === 'used_by'">
          <div v-if="record.references.length" class="flex flex-wrap gap-x-2">
            <RouterLink
              v-for="site in usersOf(record.references).sites"
              :key="site"
              :to="`/sites/${encodeURIComponent(site)}`"
            >
              {{ site }}
            </RouterLink>
            <span
              v-for="file in usersOf(record.references).files"
              :key="file"
              class="font-mono break-all"
            >
              {{ file }}
            </span>
          </div>
          <span v-else class="text-gray-500 dark:text-gray-400">{{ $gettext('Not used') }}</span>
        </template>

        <template v-else-if="column.key === 'updated_at'">
          {{ formatDateTime(record.updated_at) }}
        </template>

        <template v-else-if="column.key === 'actions'">
          <ASpace :size="0">
            <AButton
              type="link"
              size="small"
              :data-testid="`basic-auth-edit-${record.slug}`"
              @click="openEditor(record)"
            >
              {{ $gettext('Edit') }}
            </AButton>
            <AButton
              type="link"
              size="small"
              danger
              :data-testid="`basic-auth-delete-${record.slug}`"
              @click="confirmDelete(record)"
            >
              {{ $gettext('Delete') }}
            </AButton>
          </ASpace>
        </template>
      </template>
    </ATable>

    <BasicAuthEditor
      v-model:open="isEditorOpen"
      :file="editing"
      @changed="loadData"
    />
  </ACard>
</template>
