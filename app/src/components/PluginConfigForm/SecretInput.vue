<script setup lang="ts">
import {
  CONFIGURATION_SECRET_MASK,
  configurationSecretBlankValue,
  configurationSecretDisplayValue,
  configurationSecretMaskVisible,
  configurationSecretPlaceholder,
  configurationSecretRememberedValue,
} from './configFields'

// Edits one configuration secret of a plugin form. A stored value reads as
// the redaction placeholder: the input stays empty and the fixed mask shows
// as an overlay while the field is not focused, so typing and pasting produce
// only the typed text. The model keeps the placeholder until the user types a
// replacement, and a native blank after typing restores the remembered
// placeholder instead of dropping the key. Only the clear control sends the
// empty string, which the host treats as an explicit clear.
const props = defineProps<{
  /** The form model value: a typed secret or the redaction placeholder. */
  value?: string
  /** Shows the explicit clear control; only a host that treats a present empty string as a clear may set it. */
  clearable?: boolean
  /** Renders a multi-line input for a textarea field, so a pasted PEM key keeps its line breaks. */
  multiline?: boolean
}>()

const emit = defineEmits<{
  'update:value': [value: string]
  'clear': []
}>()

const isFocused = ref(false)

// The stored placeholder belongs to the field, not the visible text: a model
// change made by the user's own typing must not forget the stored value the
// field stands for. An explicit clear, or a model reset to an empty string or
// undefined (a kind change drops the key), forgets it, so a later blank edit
// stays an explicit clear.
const rememberedPlaceholder = ref<string>()

watch(() => props.value, value => {
  rememberedPlaceholder.value = configurationSecretRememberedValue(rememberedPlaceholder.value, value)
}, { immediate: true })

const maskVisible = computed(() => configurationSecretMaskVisible(props.value, isFocused.value))
const placeholder = computed(() => configurationSecretPlaceholder(props.value))
const displayValue = computed(() => configurationSecretDisplayValue(props.value))

function onFocus() {
  isFocused.value = true
}

function onBlur() {
  isFocused.value = false
}

function onInput(value?: string | number) {
  const next = value === undefined || value === null
    ? ''
    : String(value)
  if (next === '') {
    // A native blank keeps the stored key: the remembered placeholder comes
    // back and the mask returns.
    emit('update:value', configurationSecretBlankValue(rememberedPlaceholder.value))
    return
  }
  emit('update:value', next)
}

function onClear() {
  rememberedPlaceholder.value = undefined
  emit('clear')
}
</script>

<template>
  <div class="flex items-start gap-2">
    <div class="relative flex-1">
      <ATextarea
        v-if="props.multiline"
        :value="displayValue"
        :placeholder="placeholder"
        :rows="4"
        autocomplete="new-password"
        @focus="onFocus"
        @blur="onBlur"
        @update:value="onInput"
      />
      <AInputPassword
        v-else
        :value="displayValue"
        :placeholder="placeholder"
        autocomplete="new-password"
        @focus="onFocus"
        @blur="onBlur"
        @update:value="onInput"
      />
      <span
        v-if="maskVisible"
        class="secret-mask-overlay"
        :class="{ 'secret-mask-overlay--multiline': props.multiline }"
        aria-hidden="true"
      >{{ CONFIGURATION_SECRET_MASK }}</span>
    </div>
    <AButton
      v-if="props.clearable"
      size="small"
      @click="onClear"
    >
      {{ $gettext('Clear') }}
    </AButton>
  </div>
</template>

<style scoped>
/* Aligned with the input's text start; pointer events stay with the input. */
.secret-mask-overlay {
  position: absolute;
  inset-block: 0;
  left: 11px;
  display: flex;
  align-items: center;
  pointer-events: none;
  user-select: none;
  color: var(--ant-color-text);
}

/* A multi-line control keeps the mask on its first line, not on the middle of the box. */
.secret-mask-overlay--multiline {
  align-items: flex-start;
  padding-top: 5px;
}
</style>
