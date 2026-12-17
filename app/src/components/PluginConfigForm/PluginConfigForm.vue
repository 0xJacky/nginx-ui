<script setup lang="ts">
import type { ConfigurationField } from '@/api/plugin'
import ListFieldInput from '@/components/ListFieldInput'
import { translatePluginText } from '@/plugin/text'
import {
  clearConfigurationSecretValue,
  configurationFieldControl,
  configurationSecretControlLocks,
  configurationSecretDisplayValue,
  configurationSecretMultiline,
  parseConfigurationList,
  updateConfigurationList,
  updateConfigurationSecretValue,
} from './configFields'
import SecretInput from './SecretInput.vue'

// Renders the form a plugin declares for a notify channel, a probe kind, a
// storage backend or a deploy target.
// It only renders form items, so it must sit inside an AForm of the caller.
// Every value is a string, as on the wire: numbers in decimal, booleans as
// "true" or "false".
const props = withDefaults(defineProps<{
  fields: ConfigurationField[]
  /**
   * Offers the explicit clear control of a secret field. Only a caller whose
   * host treats a key present with an empty string as a clear may set it; the
   * other callers keep the plain blank semantics.
   */
  clearStoredSecret?: boolean
}>(), {
  clearStoredSecret: false,
})

const values = defineModel<Record<string, string>>({
  default: () => ({}),
})

function update(key: string, value: string | number | null | undefined) {
  const next = { ...values.value }
  if (value === undefined || value === null || value === '')
    delete next[key]
  else
    next[key] = String(value)
  values.value = next
}

// A field that starts as a redacted value keeps the masked control while the
// user edits it, including an explicit clear: the control must not change
// under the user's hands and drop the focus that later keystrokes need. Only
// a model reset (undefined, as when a form reset or a kind change drops the
// key) releases the latch, and a cleared list field releases it so the Clear
// control brings the list editor back. The map is derived from the live
// values so a restored redacted target latches again without any per-field
// state.
const secretLocks = ref<Record<string, boolean>>({})

watch(values, next => {
  secretLocks.value = configurationSecretControlLocks(secretLocks.value, next, props.fields)
}, { deep: true, immediate: true })

// A redacted value renders as a masked input whatever its declared type, so
// the placeholder never reaches a typed control that cannot parse it. A
// latched field keeps that control while the user replaces or clears the
// value. The list fallback lives in configurationFieldControl, before this
// decision, so an opaque list value never parses into no rows.
function controlOf(field: ConfigurationField) {
  return configurationFieldControl(
    field,
    values.value[field.key],
    secretLocks.value[field.key] ?? false,
  )
}

// A typed control shows a redacted value as empty while the placeholder stays
// in the model, so an untouched field still blocks a save.
function displayValue(key: string): string | undefined {
  return configurationSecretDisplayValue(values.value[key])
}

// A blank echo keeps the stored placeholder; typing replaces it. Only a
// caller that opted into clearStoredSecret keeps the key present on an
// explicit clear, which the host tells apart from an untouched echo; the
// other callers keep deleting the key on a blank, as before.
function onSecret(key: string, value: string) {
  if (!props.clearStoredSecret) {
    update(key, value)
    return
  }
  const next = { ...values.value }
  next[key] = updateConfigurationSecretValue(values.value[key], value)
  values.value = next
}

// Only the clear control of the caller sends an empty string.
function onSecretClear(key: string) {
  const next = { ...values.value }
  next[key] = clearConfigurationSecretValue()
  values.value = next
}

function numberValue(key: string): number | undefined {
  const raw = displayValue(key)
  if (raw === undefined || raw === '')
    return undefined
  const parsed = Number(raw)
  return Number.isNaN(parsed)
    ? undefined
    : parsed
}

function onNumber(key: string, value: number | string | null) {
  update(key, value)
}

function onBool(key: string, checked: boolean | string | number) {
  update(key, checked === true
    ? 'true'
    : 'false')
}

// A list field is one config string holding a JSON array of strings. Zero rows
// delete the key, since an absent value is an empty field; an opaque current
// value stays verbatim instead of being dropped. A caller that opted into
// clearStoredSecret keeps the explicit clear when the rows end empty, so a
// save can still tell the cleared key apart from an untouched echo; only the
// deploy target editor opts in, other callers keep the blank semantics.
function onList(key: string, list: string[], clearOnEmpty: boolean) {
  const next = { ...values.value }
  const updated = updateConfigurationList(values.value[key], list, clearOnEmpty)
  if (updated === undefined)
    delete next[key]
  else
    next[key] = updated
  values.value = next
}
</script>

<template>
  <AFormItem
    v-for="field in props.fields"
    :key="field.key"
    :label="translatePluginText(field.display_name)"
    :extra="translatePluginText(field.help_text) || undefined"
    :required="field.required"
  >
    <ASwitch
      v-if="controlOf(field) === 'bool'"
      :checked="displayValue(field.key) === 'true'"
      @change="(checked: boolean | string | number) => onBool(field.key, checked)"
    />
    <AInputNumber
      v-else-if="controlOf(field) === 'number'"
      :value="numberValue(field.key)"
      class="w-full"
      @change="(value: number | string | null) => onNumber(field.key, value)"
    />
    <ATextarea
      v-else-if="controlOf(field) === 'textarea'"
      :value="displayValue(field.key)"
      :rows="4"
      @update:value="(value?: string | number) => update(field.key, value)"
    />
    <ListFieldInput
      v-else-if="controlOf(field) === 'list'"
      :value="parseConfigurationList(values[field.key])"
      :secret="field.secret"
      @update:value="(list: string[]) => onList(field.key, list, props.clearStoredSecret)"
    />
    <SecretInput
      v-else-if="controlOf(field) === 'secret'"
      :value="values[field.key]"
      :multiline="configurationSecretMultiline(field)"
      :clearable="props.clearStoredSecret"
      @update:value="(value: string) => onSecret(field.key, value)"
      @clear="onSecretClear(field.key)"
    />
    <AInput
      v-else
      :value="displayValue(field.key)"
      @update:value="(value?: string | number) => update(field.key, value)"
    />
  </AFormItem>
</template>
