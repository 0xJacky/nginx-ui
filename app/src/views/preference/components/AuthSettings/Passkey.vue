<script setup lang="ts">
import type { Passkey } from '@/api/passkey'
import { DeleteOutlined, EditOutlined, KeyOutlined } from '@antdv-next/icons'
import { message } from 'antdv-next'
import dayjs from 'dayjs'
import relativeTime from 'dayjs/plugin/relativeTime'
import passkey from '@/api/passkey'
import { List, ListItem, ListItemMeta } from '@/components/List'
import ReactiveFromNow from '@/components/ReactiveFromNow'
import { formatDateTime } from '@/lib/helper'
import { useUserStore } from '@/pinia'
import AddPasskey from './AddPasskey.vue'

dayjs.extend(relativeTime)

const user = useUserStore()

const getListLoading = ref(true)
const data = ref([]) as Ref<Passkey[]>
const passkeyName = ref('')

function getList() {
  getListLoading.value = true
  passkey.getList().then(r => {
    data.value = r
    void user.refreshTwoFAStatus()
  }).finally(() => {
    getListLoading.value = false
  })
}

onMounted(() => {
  getList()
})

const modifyIdx = ref(-1)
const cannotRemoveLast = computed(() => user.twoFAStatus.required && !user.twoFAStatus.otp_status && data.value.length <= 1)
function update(id: number, record: Passkey) {
  passkey.update(id, record).then(() => {
    getList()
    modifyIdx.value = -1
    message.success($gettext('Update successfully'))
  })
}

function remove(item: Passkey) {
  passkey.remove(item.id).then(() => {
    getList()
    void user.refreshTwoFAStatus()
    message.success($gettext('Remove successfully'))

    // if current passkey is removed, clear it from user store
    if (user.passkeyLoginAvailable && user.passkeyRawId === item.raw_id)
      user.passkeyRawId = ''
  })
}
</script>

<template>
  <div>
    <div>
      <h3>
        {{ $gettext('Passkey') }}
      </h3>
      <p>
        {{ $gettext('Passkeys are webauthn credentials that validate your identity using touch, '
          + 'facial recognition, a device password, or a PIN. '
          + 'They can be used as a password replacement or as a 2FA method.') }}
      </p>
    </div>
    <List
      class="mt-4"
      bordered
      :data-source="data"
    >
      <template #header>
        <div class="flex items-center justify-between">
          <div class="font-bold">
            {{ $gettext('Your passkeys') }}
          </div>
          <AddPasskey @created="() => getList()" />
        </div>
      </template>
      <template #renderItem="{ item, index }">
        <ListItem>
          <ListItemMeta>
            <template #title>
              <div class="flex gap-2">
                <KeyOutlined />
                <div v-if="index !== modifyIdx">
                  {{ item.name }}
                </div>
                <div v-else>
                  <AInput v-model:value="passkeyName" />
                </div>
              </div>
            </template>
            <template #description>
              {{ $gettext('Created at') }}: {{ formatDateTime(item.created_at) }} · {{
                $gettext('Last used at') }}: <ReactiveFromNow :time="item.last_used_at" />
            </template>
          </ListItemMeta>
          <template #actions>
            <div v-if="modifyIdx !== index">
              <AButton
                type="link"
                size="small"
                @click="() => {
                  modifyIdx = index
                  passkeyName = item.name
                }"
              >
                <EditOutlined />
              </AButton>

              <APopconfirm
                :disabled="cannotRemoveLast"
                :title="$gettext('Are you sure to delete this passkey immediately?')"
                @confirm="() => remove(item)"
              >
                <AButton
                  type="link"
                  danger
                  :disabled="cannotRemoveLast"
                  size="small"
                >
                  <DeleteOutlined />
                </AButton>
              </APopconfirm>
            </div>
            <div v-else>
              <AButton
                size="small"
                @click="() => update(item.id, { ...item, name: passkeyName })"
              >
                {{ $gettext('Save') }}
              </AButton>

              <AButton
                type="link"
                size="small"
                @click="() => {
                  modifyIdx = -1
                  passkeyName = item.name
                }"
              >
                {{ $gettext('Cancel') }}
              </AButton>
            </div>
          </template>
        </ListItem>
      </template>
    </List>
  </div>
</template>

<style scoped lang="less">

</style>
