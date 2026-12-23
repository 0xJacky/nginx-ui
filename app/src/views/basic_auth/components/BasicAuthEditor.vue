<script setup lang="ts">
import type { SelectProps } from 'antdv-next'
import type { BasicAuthFile, BasicAuthHashFormat } from '@/api/basic_auth'
import { DeleteOutlined, KeyOutlined } from '@antdv-next/icons'
import { message } from 'antdv-next'
import basicAuth from '@/api/basic_auth'

const props = defineProps<{
  // File to edit; undefined to create a new one.
  file?: BasicAuthFile
}>()

const emit = defineEmits<{
  changed: []
}>()

const open = defineModel<boolean>('open', { default: false })

// The saved file. Users are changed one by one and apply at once, so a new
// file is created first and stays open to add them.
const current = ref<BasicAuthFile>()
const form = reactive({
  name: '',
  slug: '',
  hash_format: 'auto' as BasicAuthHashFormat,
})
const user = reactive({
  username: '',
  password: '',
  // Set while the password of an existing user is changed.
  isExisting: false,
})
const isSlugTouched = ref(false)
const isSaving = ref(false)
const isSavingUser = ref(false)

const hashOptions = computed<SelectProps['options']>(() => [
  {
    label: $gettext('Automatic'),
    value: 'auto',
  },
  {
    label: 'SHA-512 ($6$)',
    value: 'sha512',
  },
  {
    label: 'Apache MD5 ($apr1$)',
    value: 'apr1',
  },
])

function resetUser() {
  Object.assign(user, {
    username: '',
    password: '',
    isExisting: false,
  })
}

watch(open, value => {
  resetUser()
  if (!value)
    return
  current.value = props.file
  isSlugTouched.value = false
  Object.assign(form, {
    name: props.file?.name ?? '',
    slug: props.file?.slug ?? '',
    hash_format: props.file?.hash_format ?? 'auto',
  })
})

watch(() => form.name, name => {
  if (!current.value && !isSlugTouched.value)
    form.slug = name.toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-+|-+$/g, '').slice(0, 63)
})

async function save() {
  isSaving.value = true
  try {
    const isNew = !current.value
    current.value = current.value
      ? await basicAuth.updateItem(current.value.id, { name: form.name, hash_format: form.hash_format })
      : await basicAuth.createItem({ ...form })
    message.success(isNew
      ? $gettext('Password file created. Add its users now.')
      : $gettext('Saved successfully'))
    emit('changed')
  }
  catch {
    // The request layer already shows the error.
  }
  finally {
    isSaving.value = false
  }
}

async function changeUsers(request: Promise<BasicAuthFile>, success: string) {
  isSavingUser.value = true
  try {
    current.value = await request
    message.success(success)
    resetUser()
    emit('changed')
  }
  catch {
    // The request layer already shows the error.
  }
  finally {
    isSavingUser.value = false
  }
}

function saveUser() {
  if (!current.value || !user.username || !user.password)
    return
  if (user.isExisting) {
    changeUsers(
      basicAuth.setPassword(current.value.id, user.username, user.password),
      $gettext('Password of %{name} changed', { name: user.username }),
    )
  }
  else {
    changeUsers(
      basicAuth.addUser(current.value.id, user.username, user.password),
      $gettext('User %{name} added', { name: user.username }),
    )
  }
}

function editUser(username: string) {
  Object.assign(user, {
    username,
    password: '',
    isExisting: true,
  })
}

function deleteUser(username: string) {
  if (current.value)
    changeUsers(basicAuth.deleteUser(current.value.id, username), $gettext('User %{name} deleted', { name: username }))
}
</script>

<template>
  <ADrawer
    v-model:open="open"
    :title="current ? $gettext('Edit Password File %{name}', { name: current.name }) : $gettext('Create Password File')"
    :size="640"
    destroy-on-hidden
    data-testid="basic-auth-editor"
  >
    <AForm layout="vertical">
      <AFlex gap="middle" wrap>
        <AFormItem :label="$gettext('Name')" required class="min-w-60 flex-1">
          <AInput
            v-model:value="form.name"
            :maxlength="100"
            :placeholder="$gettext('Staff')"
            data-testid="basic-auth-name"
          />
        </AFormItem>
        <AFormItem
          :label="$gettext('Identifier')"
          required
          class="min-w-60 flex-1"
          :extra="current
            ? $gettext('Fixed after creation, so sites keep working when the file is renamed.')
            : $gettext('Names the file; lowercase letters, digits and hyphens.')"
        >
          <AInput
            v-model:value="form.slug"
            class="font-mono"
            :disabled="!!current"
            placeholder="staff"
            data-testid="basic-auth-slug"
            @input="isSlugTouched = true"
          />
        </AFormItem>
      </AFlex>
      <AFormItem
        :label="$gettext('Password Hash')"
        :extra="$gettext('Automatic picks the strongest format the Nginx of this system can check. Choose Apache MD5 when the sites are also deployed to a node on Windows, macOS or OpenWrt. Existing passwords keep their format until they are changed.')"
      >
        <ASelect
          v-model:value="form.hash_format"
          class="w-full max-w-60"
          :options="hashOptions"
          data-testid="basic-auth-hash"
        />
      </AFormItem>
      <AButton
        type="primary"
        :loading="isSaving"
        :disabled="!form.name.trim() || !form.slug"
        data-testid="basic-auth-save"
        @click="save"
      >
        {{ current ? $gettext('Save') : $gettext('Create') }}
      </AButton>
    </AForm>

    <template v-if="current">
      <ADivider />
      <h3>{{ $gettext('Users') }}</h3>
      <p class="mt-0 text-gray-500 dark:text-gray-400">
        {{ $gettext('Changes apply at once, without a reload of Nginx.') }}
        {{ $gettext('The nodes of the sites that use this file are updated in the background. You get a notification when that fails.') }}
      </p>

      <div
        v-for="name in current.users"
        :key="name"
        class="flex items-center justify-between py-1 border-b border-solid border-0 border-gray-200 dark:border-gray-700"
        data-testid="basic-auth-user"
      >
        <span class="font-mono break-all">{{ name }}</span>
        <ASpace :size="0">
          <AButton type="text" size="small" :title="$gettext('Change Password')" :aria-label="$gettext('Change Password')" @click="editUser(name)">
            <template #icon>
              <KeyOutlined />
            </template>
          </AButton>
          <APopconfirm
            :title="$gettext('Delete user %{name}?', { name })"
            :ok-text="$gettext('Delete')"
            :cancel-text="$gettext('Cancel')"
            @confirm="deleteUser(name)"
          >
            <AButton type="text" size="small" danger :title="$gettext('Delete')" :aria-label="$gettext('Delete')">
              <template #icon>
                <DeleteOutlined />
              </template>
            </AButton>
          </APopconfirm>
        </ASpace>
      </div>
      <p v-if="current.users.length === 0" class="text-gray-500 dark:text-gray-400">
        {{ $gettext('No users, nobody can sign in') }}
      </p>

      <AForm layout="vertical" class="mt-4" @submit.prevent>
        <AFlex gap="middle" wrap>
          <AFormItem :label="$gettext('Username')" class="min-w-50 flex-1">
            <AInput
              v-model:value="user.username"
              :disabled="user.isExisting"
              :maxlength="64"
              autocomplete="off"
              data-testid="basic-auth-username"
            />
          </AFormItem>
          <AFormItem :label="user.isExisting ? $gettext('New Password') : $gettext('Password')" class="min-w-50 flex-1">
            <AInputPassword
              v-model:value="user.password"
              autocomplete="new-password"
              data-testid="basic-auth-password"
              @press-enter="saveUser"
            />
          </AFormItem>
        </AFlex>
        <ASpace>
          <AButton
            type="primary"
            :loading="isSavingUser"
            :disabled="!user.username || !user.password"
            data-testid="basic-auth-save-user"
            @click="saveUser"
          >
            {{ user.isExisting ? $gettext('Change Password') : $gettext('Add User') }}
          </AButton>
          <AButton v-if="user.isExisting" @click="resetUser">
            {{ $gettext('Cancel') }}
          </AButton>
        </ASpace>
      </AForm>
    </template>
  </ADrawer>
</template>
