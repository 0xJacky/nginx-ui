<script setup lang="ts">
import type { AdvisoryIgnoreScope } from '../../certAdvisory'
import type { CertAdvisoryFinding } from '@/api/cert_advisory'
import certAdvisory from '@/api/cert_advisory'
import { advisoryTitle, ignorePayload, ignoreScopeLabel, ignoreScopesFor } from '../../certAdvisory'

const emit = defineEmits<{
  ignored: []
}>()

const { message } = useGlobalApp()

const open = ref(false)
const saving = ref(false)
const finding = ref<CertAdvisoryFinding>()
const scope = ref<AdvisoryIgnoreScope>('finding')
const reason = ref('')

const scopeOptions = computed(() => finding.value
  ? ignoreScopesFor(finding.value).map(value => ({
      value,
      label: ignoreScopeLabel(value),
    }))
  : [])

function show(target: CertAdvisoryFinding) {
  finding.value = target
  scope.value = ignoreScopesFor(target)[0]
  reason.value = ''
  open.value = true
}

defineExpose({ show })

async function submit() {
  if (!finding.value)
    return
  saving.value = true
  try {
    await certAdvisory.add_ignore(ignorePayload(finding.value, scope.value, reason.value))
    message.success($gettext('Advisory ignored'))
    open.value = false
    emit('ignored')
  }
  catch {
    // The request layer already shows the error.
  }
  finally {
    saving.value = false
  }
}
</script>

<template>
  <AModal
    v-model:open="open"
    :title="$gettext('Ignore advisory')"
    :ok-text="$gettext('Ignore')"
    :confirm-loading="saving"
    destroy-on-hidden
    @ok="submit"
  >
    <template v-if="finding">
      <p class="advisory-ignore-subject">
        {{ advisoryTitle(finding.rule_id) }}
        <template v-if="finding.cert_name">
          · {{ finding.cert_name }}
        </template>
      </p>
      <AForm layout="vertical">
        <AFormItem :label="$gettext('Scope')">
          <ARadioGroup v-model:value="scope" class="flex flex-col gap-2">
            <ARadio v-for="option in scopeOptions" :key="option.value" :value="option.value">
              {{ option.label }}
            </ARadio>
          </ARadioGroup>
        </AFormItem>
        <AFormItem
          :label="$gettext('Reason')"
          :help="$gettext('Ignored advisories no longer count as needing action and send no notifications. They can be restored in the migration guide.')"
        >
          <ATextarea
            v-model:value="reason"
            :auto-size="{ minRows: 2, maxRows: 5 }"
            :maxlength="500"
            :placeholder="$gettext('Optional, e.g. renewed outside Nginx UI')"
          />
        </AFormItem>
      </AForm>
    </template>
  </AModal>
</template>

<style scoped lang="less">
.advisory-ignore-subject {
  margin-bottom: 16px;
  color: var(--ant-color-text-secondary);
  overflow-wrap: anywhere;
}
</style>
