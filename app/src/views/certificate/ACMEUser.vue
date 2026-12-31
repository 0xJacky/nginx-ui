<script setup lang="ts">
import type { StdTableColumn } from '@uozi-admin/curd'
import type { AcmeUser } from '@/api/acme_user'
import { StdCurd } from '@uozi-admin/curd'
import { message } from 'antdv-next'

import acme_user from '@/api/acme_user'
import { useReadOnly } from '@/composables/useReadOnly'
import { acmeUserColumns } from './acmeUserColumns'

const { curdProps } = useReadOnly()

const columns: ComputedRef<StdTableColumn[]> = computed(() => acmeUserColumns())

// The form sends an emptied CA directory as null, which the server reads as
// "no change" instead of the default CA.
function sendBlankCaDir(data: Record<string, unknown>) {
  data.ca_dir ??= ''
  return true
}

function register(id: number, data: AcmeUser) {
  acme_user.register(id).then(r => {
    data.registration = r.registration
    message.success($gettext('Register successfully'))
  }).catch(e => {
    message.error(e?.message ?? $gettext('Register failed'))
  })
}
</script>

<template>
  <StdCurd
    v-bind="curdProps"
    :title="$gettext('ACME User')"
    :columns="columns"
    disable-export
    :api="acme_user"
    :before-save="sendBlankCaDir"
  >
    <template #edit="{ data }: {data: AcmeUser}">
      <template v-if="data.id > 0 ">
        <div class="mb-2">
          <label>{{ $gettext('Registration Status') }}</label>
        </div>
        <template v-if="data?.registration?.body?.status === 'valid'">
          <ATag color="green">
            {{ $gettext('Valid') }}
          </ATag>
        </template>
        <template v-else>
          <ATag color="red">
            {{ $gettext('Invalid') }}
          </ATag>
        </template>

        <AButton
          type="link"
          @click="register(data.id, data)"
        >
          {{ $gettext('Register') }}
        </AButton>
      </template>
    </template>
  </StdCurd>
</template>

<style scoped lang="less">

</style>
