<script setup lang="ts">
import type { AutoCertOptions } from '@/api/auto_cert'
import { SyncOutlined } from '@antdv-next/icons'
import { message } from 'antdv-next'
import { useReadOnly } from '@/composables/useReadOnly'
import { useGlobalStore } from '@/pinia'
import { useCertStore } from '../store'
import IssueCertModal from './IssueCertModal.vue'

defineProps<{
  options: AutoCertOptions
  /** Primary button labelled "Renew now" for page headers, a compact link otherwise. */
  primary?: boolean
}>()

const emit = defineEmits<{
  renewed: [void]
  saved: [void]
}>()

const { isReadOnly } = useReadOnly()

const certStore = useCertStore()
const refModal = useTemplateRef('refModal')

async function issueCert() {
  await certStore.save()
  message.success($gettext('Save successfully'))
  emit('saved')

  // refModal is mounted alongside this button via force-render, so it
  // is guaranteed to be available by the time @click fires.
  refModal.value!.start().then(() => {
    message.success($gettext('Renew successfully'))
    emit('renewed')
  }).catch(() => {
    // Closed without success; the failure is already shown in the dialog's log.
  })
}

const globalStore = useGlobalStore()
const { processingStatus } = storeToRefs(globalStore)
</script>

<template>
  <div class="inline-block">
    <ATooltip
      v-if="primary"
      :title="processingStatus.auto_cert_processing ? $gettext('AutoCert is running, please wait...') : undefined"
    >
      <AButton
        type="primary"
        :disabled="isReadOnly || processingStatus.auto_cert_processing"
        @click="issueCert"
      >
        <template #icon>
          <SyncOutlined />
        </template>
        {{ $gettext('Renew now') }}
      </AButton>
    </ATooltip>
    <ATooltip
      v-else
      :title="processingStatus.auto_cert_processing ? $gettext('AutoCert is running, please wait...') : undefined"
    >
      <AButton
        color="orange"
        variant="link"
        size="small"
        :loading="processingStatus.auto_cert_processing"
        :aria-label="$gettext('Renew Certificate')"
        @click="issueCert"
      >
        <template #icon>
          <SyncOutlined />
        </template>
        <span class="max-sm:hidden">{{ $gettext('Renew') }}</span>
      </AButton>
    </ATooltip>
    <IssueCertModal
      ref="refModal"
      :title="$gettext('Renew Certificate')"
      :options
    />
  </div>
</template>
