<script setup lang="ts">
import type { Cert } from '@/api/cert'
import { message } from 'antdv-next'
import { recordIssueOptions } from '../issueOptions'
import IssueCertModal from './IssueCertModal.vue'

const props = defineProps<{
  cert: Cert
}>()

const emit = defineEmits<{
  retried: []
}>()

const refModal = useTemplateRef('refModal')

const issueOptions = computed(() => recordIssueOptions(props.cert))

function openAndRetry() {
  // refModal is bound to a component rendered alongside this button,
  // so it is guaranteed to be mounted by the time @click fires.
  refModal.value!
    .start()
    .then(() => {
      message.success($gettext('Certificate issued successfully'))
      emit('retried')
    })
    .catch(() => {
      // Error already surfaced inside ObtainCertLive's log.
    })
}
</script>

<template>
  <AButton
    type="link"
    size="small"
    @click="openAndRetry"
  >
    {{ $gettext('Retry') }}
  </AButton>
  <IssueCertModal
    ref="refModal"
    :title="$gettext('Retry Certificate Issuance')"
    :options="issueOptions"
  />
</template>
