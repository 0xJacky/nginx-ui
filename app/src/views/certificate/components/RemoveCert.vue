<script setup lang="ts">
import type { Cert } from '@/api/cert'
import { message } from 'antdv-next'
import cert from '@/api/cert'
import use2FAModal from '@/components/TwoFA/use2FAModal'
import { AutoCertState } from '@/constants'
import { openSecureWebSocket } from '@/lib/websocket'

const props = defineProps<{
  id: number
  disabled?: boolean
  certificate?: Cert // Certificate full information
  /** Renders no button; the caller opens the dialog through `open`. */
  hideTrigger?: boolean
}>()

const emit = defineEmits(['removed'])

const otpModal = use2FAModal()

const modalVisible = ref(false)
const confirmLoading = ref(false)
const shouldRevoke = ref(false)
const deleteOnRevokeFailure = ref(true)
const revokeInput = ref('')
// Files on the node a delegated certificate was issued for stay by default.
const removeRemote = ref(false)

const delegatedNodeName = computed(() => props.certificate?.delegated_node_id
  ? props.certificate.delegated_node_name || `#${props.certificate.delegated_node_id}`
  : '')

// Managed certificates renew through ACME, including ones whose renewal is paused
const isManagedCertificate = computed(() => {
  return props.certificate?.auto_cert === AutoCertState.Enable
    || props.certificate?.auto_cert === AutoCertState.Paused
})

// Handle certificate deletion
function handleDelete() {
  // Open the combined modal directly
  modalVisible.value = true
}

defineExpose({ open: handleDelete })

// Close modal and refresh list
function handleRemoved() {
  modalVisible.value = false
  confirmLoading.value = false
  emit('removed')
}

// Handle confirmation
async function handleConfirm() {
  // If revocation is checked but confirmation text is not correct
  if (shouldRevoke.value && revokeInput.value !== $gettext('Revoke')) {
    message.error($gettext('Please type "Revoke" to confirm'))
    return
  }

  confirmLoading.value = true

  if (shouldRevoke.value) {
    let socket: WebSocket
    try {
      const secureSessionId = await otpModal.open()
      const { ws } = await openSecureWebSocket(`/api/certs/${props.id}/revoke`, secureSessionId, undefined, {
        delete_on_failure: deleteOnRevokeFailure.value ? 'true' : undefined,
        remove_remote: removeRemote.value ? 'true' : undefined,
      })
      socket = ws.value!
    }
    catch {
      confirmLoading.value = false
      return
    }

    socket.onmessage = m => {
      const response = JSON.parse(m.data)

      if (response.status === 'success') {
        message.success($gettext('Certificate removed successfully'))
        handleRemoved()
      }
      else if (response.status === 'warning') {
        // Either the record was deleted although the revocation failed, or it
        // was kept because the certificate is being issued again
        message.warning($gettext(response.message, response.args), 10)
        handleRemoved()
      }
      else if (response.status === 'error') {
        message.error(response.message
          ? $gettext(response.message, response.args)
          : $gettext('Failed to revoke certificate'))
        confirmLoading.value = false
      }
    }

    socket.onerror = () => {
      message.error($gettext('WebSocket connection error'))
      confirmLoading.value = false
    }
  }
  else {
    // Only remove certificate from database
    cert.remove(props.id, removeRemote.value).then(() => {
      message.success($gettext('Certificate removed successfully'))
      handleRemoved()
    }).catch(error => {
      message.error(error.message || $gettext('Failed to delete certificate'))
      confirmLoading.value = false
    })
  }
}

// Handle modal cancel
function handleCancel() {
  modalVisible.value = false
  shouldRevoke.value = false
  deleteOnRevokeFailure.value = true
  revokeInput.value = ''
  removeRemote.value = false
}
</script>

<template>
  <div class="inline-block">
    <AButton
      v-if="!hideTrigger"
      type="link"
      size="small"
      danger
      :disabled
      @click="handleDelete"
    >
      {{ $gettext('Delete') }}
    </AButton>

    <AModal
      v-model:open="modalVisible"
      :title="$gettext('Delete Certificate')"
      :confirm-loading="confirmLoading"
      :ok-button-props="{
        disabled: (shouldRevoke && revokeInput !== $gettext('Revoke')),
      }"
      @ok="handleConfirm"
      @cancel="handleCancel"
    >
      <template v-if="delegatedNodeName">
        <AAlert
          type="warning"
          show-icon
          :title="$gettext('This instance stops renewing the certificate and deletes its own copy. The files on %{node} stay unless you remove them below.', { node: delegatedNodeName })"
          class="mb-4"
        />
        <div class="mb-4">
          <ACheckbox v-model:checked="removeRemote">
            {{ $gettext('Also remove the certificate files from %{node}', { node: delegatedNodeName }) }}
          </ACheckbox>
          <div class="remove-remote-help mt-1 ml-6">
            {{ $gettext('They are kept when the Nginx configuration of the node still loads them.') }}
          </div>
        </div>
      </template>
      <AAlert
        v-else
        type="warning"
        show-icon
        :title="$gettext('This operation will only remove the certificate from the database. The certificate files on the file system will not be deleted.')"
        class="mb-4"
      />

      <div v-if="isManagedCertificate" class="mb-4">
        <ACheckbox v-model:checked="shouldRevoke">
          {{ $gettext('Revoke this certificate') }}
        </ACheckbox>
        <div v-if="shouldRevoke" class="mt-2 ml-6">
          <ACheckbox v-model:checked="deleteOnRevokeFailure">
            {{ $gettext('Delete the certificate even if revocation fails') }}
          </ACheckbox>
        </div>
      </div>

      <div v-if="shouldRevoke">
        <AAlert
          type="error"
          show-icon
          :title="$gettext('Revoking a certificate will affect any services currently using it. This action cannot be undone.')"
          class="mb-4"
        />

        <p>{{ $gettext('To confirm revocation, please type "Revoke" in the field below:') }}</p>
        <AInput v-model:value="revokeInput" />
      </div>
    </AModal>
  </div>
</template>

<style scoped lang="less">
.remove-remote-help {
  font-size: 13px;
  color: var(--ant-color-text-secondary);
}
</style>
