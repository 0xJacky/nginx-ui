<script setup lang="ts">
import type { AutoCertOptions } from '@/api/auto_cert'
import type { CertAdvisoryFinding } from '@/api/cert_advisory'
import cert from '@/api/cert'
import certAdvisory from '@/api/cert_advisory'
import { fixActionLabel, guidedAction, reissueOptions } from '../../certAdvisory'
import IssueCertModal from '../IssueCertModal.vue'
import AdvisoryIgnoreModal from './AdvisoryIgnoreModal.vue'

const props = defineProps<{
  finding: CertAdvisoryFinding
  /** Shown inside the editor of the certificate, which needs no link to itself. */
  inEditor?: boolean
}>()

const emit = defineEmits<{
  /** The finding was fixed, ignored or the certificate reissued. */
  changed: []
}>()

const { message } = useGlobalApp()
const router = useRouter()

const ignoreModal = useTemplateRef('ignoreModal')
const issueModal = useTemplateRef('issueModal')

const guided = computed(() => {
  if (props.finding.fix !== 'guided')
    return undefined
  if (props.inEditor && props.finding.rule_id === 'ca_discontinued')
    return undefined
  return guidedAction(props.finding)
})

const fixing = ref(false)
const reissue = ref<AutoCertOptions>()

// Keeps the finding on screen until the dialog settles: refreshing earlier
// would unmount the dialog while it issues.
async function startReissue(certId: number) {
  try {
    reissue.value = reissueOptions(await cert.getItem(certId))
  }
  catch {
    emit('changed')
    return
  }
  // Let the modal receive the options before it starts issuing.
  await nextTick()
  issueModal.value
    ?.start()
    .then(() => {
      message.success($gettext('Certificate issued successfully'))
      emit('changed')
    })
    .catch(() => {
      // The issue dialog shows the error; the fix itself is already saved.
      emit('changed')
    })
}

async function fix() {
  fixing.value = true
  try {
    const result = await certAdvisory.fix(props.finding.cert_id, props.finding.rule_id)
    if (result.reissue_required) {
      message.success($gettext('OCSP Must Staple turned off, issuing the certificate again'))
      await startReissue(props.finding.cert_id)
    }
    else {
      message.success(props.finding.rule_id === 'auto_renewal_disabled'
        ? $gettext('Automatic renewal turned on')
        : $gettext('Advisory fixed'))
      emit('changed')
    }
  }
  catch {
    // The request layer already shows the error.
  }
  finally {
    fixing.value = false
  }
}

function go() {
  if (guided.value)
    router.push(guided.value.to)
}
</script>

<template>
  <AFlex wrap gap="small" align="center">
    <AButton
      v-if="finding.fix === 'auto' && finding.cert_id"
      size="small"
      type="primary"
      :loading="fixing"
      @click="fix"
    >
      {{ fixActionLabel(finding.rule_id) }}
    </AButton>
    <AButton
      v-else-if="guided"
      size="small"
      type="primary"
      ghost
      @click="go"
    >
      {{ guided.label }}
    </AButton>
    <AButton size="small" @click="ignoreModal?.show(finding)">
      {{ $gettext('Ignore') }}
    </AButton>
    <AdvisoryIgnoreModal ref="ignoreModal" @ignored="emit('changed')" />
    <IssueCertModal
      v-if="reissue"
      ref="issueModal"
      :title="$gettext('Issue Certificate Again')"
      :options="reissue"
    />
  </AFlex>
</template>
