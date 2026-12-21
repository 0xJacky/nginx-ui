<script setup lang="ts">
import settings from '@/api/settings'
import { use2FAModal } from '@/components/TwoFA'
import { copyText } from '@/lib/helper'
import { useSensitiveInput } from './useSensitiveInput'

const props = defineProps<{
  /** Protected settings path to reveal from. Ignored when `resolve` is given. */
  path?: string
  placeholder?: string
  /**
   * Reveals a value that does not live in settings, such as a node's secret.
   * A reveal is dropped when the bound value changes while it is pending. A
   * resolve that fetches per record, in a form whose records can share the
   * same stored value (every node secret comes back redacted), must also key
   * the field by the record, so one record's secret never lands in the next.
   */
  resolve?: () => Promise<string>
}>()

const model = defineModel<string>({ default: '' })

const { message } = useGlobalApp()
const twoFAModal = use2FAModal()

const {
  displayValue,
  getValueForCopy,
  isLoading,
  show,
  toggleShow,
  updateValue,
} = useSensitiveInput(model, {
  reveal: async () => {
    await twoFAModal.open()
    return props.resolve
      ? await props.resolve()
      : (await settings.get_protected_value(props.path!)).value
  },
})

async function copyValue() {
  const value = await getValueForCopy()
  // The field moved on to another value before the stored one arrived.
  if (value === undefined) {
    message.warning($gettext('Not copied: the value changed before it was revealed'))
    return
  }

  try {
    await copyText(value)
    message.success($gettext('Copied'))
  }
  catch (error) {
    console.error(error)
    message.error($gettext('Failed to copy to clipboard'))
  }
}
</script>

<template>
  <div class="sensitive-input-shell" :class="{ 'is-protected': !show }">
    <AInput
      :value="displayValue"
      :readonly="!show"
      :placeholder="placeholder"
      :classes="{ root: 'sensitive-input-root', input: 'sensitive-input-input' }"
      @update:value="updateValue"
    >
      <template #suffix>
        <ASpace size="small">
          <a @click.prevent="copyValue">
            {{ $gettext('Copy') }}
          </a>
          <a @click.prevent="toggleShow">
            {{ show ? $gettext('Hide') : isLoading ? $gettext('Loading...') : $gettext('Show') }}
          </a>
        </ASpace>
      </template>
    </AInput>
  </div>
</template>

<style scoped lang="less">
.sensitive-input-shell {
  position: relative;
  transition: filter 0.2s ease;
  border-radius: 10px;

  &.is-protected {
    :deep(.sensitive-input-input) {
      color: transparent;
      text-shadow: 0 0 8px rgba(15, 23, 42, 0.72);
      user-select: none;
      cursor: not-allowed;
      caret-color: transparent;
    }
    :deep(.sensitive-input-root) {
      background: rgba(148, 163, 184, 0.10);
      border-color: rgba(148, 163, 184, 0.32);
    }
  }
}

.dark .sensitive-input-shell {
  &.is-protected {
    :deep(.sensitive-input-input) {
      text-shadow: 0 0 8px rgba(226, 232, 240, 0.75);
    }
  }
}

@media (prefers-color-scheme: dark) {
  .sensitive-input-shell {
    &.is-protected {
      :deep(.sensitive-input-input) {
        text-shadow: 0 0 8px rgba(226, 232, 240, 0.75);
      }
    }
  }
}
</style>
