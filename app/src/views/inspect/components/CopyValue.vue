<script setup lang="ts">
import { CheckOutlined, CopyOutlined } from '@antdv-next/icons'
import { useClipboard } from '@vueuse/core'

const props = defineProps<{
  /** What is copied; the slot shows it, or the value itself without one. */
  value: string | number | null | undefined
}>()

// legacy falls back to the selection when the page is served over plain
// HTTP, where the Clipboard API is not available.
const { copy, copied } = useClipboard({ legacy: true, copiedDuring: 1500 })
const { message } = useGlobalApp()

const text = computed(() => props.value === null || props.value === undefined
  ? ''
  : String(props.value))

async function onCopy(event: MouseEvent) {
  // A row opens its request on click; copying should not.
  event.stopPropagation()
  try {
    await copy(text.value)
    message.success($gettext('Copied'))
  }
  catch {
    message.error($gettext('Could not copy'))
  }
}
</script>

<template>
  <span class="copy-value">
    <span class="copy-value-text"><slot>{{ text }}</slot></span>
    <button
      v-if="text"
      type="button"
      class="copy-value-button"
      :title="$gettext('Copy')"
      :aria-label="$gettext('Copy %{value}', { value: text.length > 40 ? `${text.slice(0, 40)}…` : text })"
      @click="onCopy"
    >
      <CheckOutlined v-if="copied" />
      <CopyOutlined v-else />
    </button>
  </span>
</template>

<style scoped>
.copy-value {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  max-width: 100%;
  min-width: 0;
}

.copy-value-text {
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
}

.copy-value-button {
  flex: none;
  padding: 0 2px;
  border: 0;
  border-radius: 4px;
  background: transparent;
  color: rgba(0, 0, 0, 0.45);
  font-size: 12px;
  line-height: 1;
  cursor: pointer;
  opacity: 0;
  transition: opacity 0.15s;
}

/* Shown while the pointer is over the value or the cell that holds it. */
.copy-value:hover .copy-value-button,
td:hover .copy-value-button,
.copy-value-button:focus-visible {
  opacity: 1;
}

.copy-value-button:hover {
  color: #1677ff;
}

.dark .copy-value-button {
  color: rgba(255, 255, 255, 0.45);
}

.dark .copy-value-button:hover {
  color: #4096ff;
}

/* Touch screens have no hover: the button stays visible. */
@media (hover: none) {
  .copy-value-button {
    opacity: 1;
  }
}
</style>
