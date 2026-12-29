<script setup lang="ts">
import { KeyOutlined } from '@antdv-next/icons'

// The step after the password for an account whose only second factor is a
// passkey, shown when the passkey could not be used.
const emit = defineEmits<{
  retry: []
  recover: [code: string]
  cancel: []
}>()

const recoveryCode = ref('')

function submit() {
  const code = recoveryCode.value.trim()
  if (code)
    emit('recover', code)
}
</script>

<template>
  <AFlex vertical gap="middle">
    <AButton @click="emit('retry')">
      <KeyOutlined />
      {{ $gettext('Authenticate with a passkey') }}
    </AButton>
    <ADivider>
      <div class="text-sm font-normal opacity-75">
        {{ $gettext('Or') }}
      </div>
    </ADivider>
    <div>{{ $gettext('Input the recovery code:') }}</div>
    <ASpaceCompact block>
      <AInput v-model:value="recoveryCode" placeholder="xxxxx-xxxxx" @press-enter="submit" />
      <AButton type="primary" @click="submit">
        {{ $gettext('Recovery') }}
      </AButton>
    </ASpaceCompact>
    <AButton type="link" @click="emit('cancel')">
      {{ $gettext('Back to sign in') }}
    </AButton>
  </AFlex>
</template>
