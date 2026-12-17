<script setup lang="ts">
import type { CertDeployTarget } from '@/api/cert_deploy'
import { ExperimentOutlined } from '@antdv-next/icons'
import { testDeployTarget } from '@/api/cert_deploy'
import PluginConfigForm from '@/components/PluginConfigForm'
import { isConfigurationFieldEmpty } from '@/components/PluginConfigForm/configFields'
import { translatePluginText } from '@/plugin/text'
import {
  applyUserDeployKindChange,
  certificateOptions,
  deployKinds,
  findDeployKind,
  loadCertificateOptions,
  loadDeployKinds,
} from '../deployTargets'

// The kind, form values and certificate binding of a deploy target, with a
// dry run that checks the target without changing anything.
const target = defineModel<CertDeployTarget>({ required: true })

const { message } = useGlobalApp()
const testing = ref(false)

onMounted(() => {
  loadDeployKinds(true)
  loadCertificateOptions()
  target.value.cert_id ??= 0
  if (!target.value.config)
    target.value.config = {}
})

const kind = computed(() => findDeployKind(target.value.kind))

// A target whose plugin is gone keeps its stored kind selectable, so it is
// not changed by accident.
const kindOptions = computed(() => {
  const options = deployKinds.value.map(item => ({
    label: translatePluginText(item.name),
    value: item.kind,
  }))
  if (target.value.kind && !options.some(option => option.value === target.value.kind))
    options.push({ label: target.value.kind, value: target.value.kind })
  return options
})

const certOptions = computed(() => [
  {
    label: $gettext('All certificates'),
    value: 0,
  },
  ...certificateOptions.value.map(item => ({ label: item.name, value: item.id })),
])

const config = computed<Record<string, string>>({
  get: () => target.value.config ?? {},
  set: value => {
    target.value.config = value
  },
})

// Only a user picking another kind drops the values the new kind does not
// declare and the stored placeholders, because the host requires every value
// of the new kind. Hydrating a saved target into the model must never sanitize.
// The select emits update:value before change; the select is bound with :value
// rather than v-model, so the model keeps the previous kind until this handler
// captures it and assigns the new one.
function handleKindChange(value: string) {
  const previousKind = target.value.kind
  applyUserDeployKindChange(target.value, value, previousKind)
  target.value.kind = value
}

async function handleDryRun() {
  // A redacted value counts as present: the host resolves its placeholder
  // from the saved target, so an untouched field does not look missing. A
  // list field is missing when it holds no non-blank row.
  const missing = kind.value?.fields.find(field => field.required && isConfigurationFieldEmpty(field.type, config.value[field.key]))
  if (missing) {
    message.warning($gettext('Please fill in %{field}', {
      field: translatePluginText(missing.display_name),
    }))
    return
  }

  testing.value = true
  try {
    const res = await testDeployTarget({
      kind: target.value.kind,
      config: config.value,
      cert_id: target.value.cert_id ?? 0,
      target_id: target.value.id ?? 0,
    })
    message.success(res.message || $gettext('Dry run successful'))
  }
  catch {
    // The request layer shows the error.
  }
  finally {
    testing.value = false
  }
}
</script>

<template>
  <div>
    <AAlert
      v-if="!deployKinds.length"
      class="mb-4"
      type="info"
      show-icon
      :message="$gettext('No enabled plugin offers a deploy target. Install and enable a plugin with the cert.deploy capability first.')"
    />
    <AFormItem required :label="$gettext('Target Type')">
      <ASelect
        :value="target.kind"
        :options="kindOptions"
        :placeholder="$gettext('Select a target type')"
        @change="handleKindChange"
      />
    </AFormItem>
    <AAlert
      v-if="target.kind && !kind"
      class="mb-4"
      type="warning"
      show-icon
      :message="$gettext('The plugin that provides this target type is not enabled. Pushes fail until it is enabled again.')"
    />

    <!-- The kind is part of the key, so a kind change remounts the form: every
    secret input forgets a placeholder remembered for the previous kind while
    the model values, already sanitized by the change handler, persist. -->
    <PluginConfigForm
      v-if="kind"
      :key="`${target.id}-${target.kind}`"
      v-model="config"
      :fields="kind.fields"
      :clear-stored-secret="true"
    />

    <AFormItem
      :label="$gettext('Certificate')"
      :extra="$gettext('The certificate pushed to this target after every issuance and renewal.')"
    >
      <ASelect
        v-model:value="target.cert_id"
        :options="certOptions"
        show-search
        option-filter-prop="label"
      />
    </AFormItem>

    <AFormItem v-if="kind">
      <AButton
        type="primary"
        ghost
        :loading="testing"
        @click="handleDryRun"
      >
        <template #icon>
          <ExperimentOutlined />
        </template>
        {{ $gettext('Dry Run') }}
      </AButton>
    </AFormItem>
  </div>
</template>
