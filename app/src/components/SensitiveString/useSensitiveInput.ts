import type { Ref } from 'vue'
import { computed, nextTick, ref, watch } from 'vue'

export interface UseSensitiveInputOptions {
  reveal: () => Promise<string>
}

export function useSensitiveInput(
  model: Ref<string | undefined>,
  options: UseSensitiveInputOptions,
) {
  const isRevealed = ref(!model.value)
  const show = ref(!model.value)
  const isLoading = ref(false)
  // Under v-model, defineModel only emits update:modelValue: what we write
  // comes back as a prop when the parent re-renders, on the next flush. Keep
  // the written value until then so that echo is not taken for an external
  // load, which would lock the field again after each keystroke or reveal.
  // The echo must equal what was written: a parent that rewrites it (such as
  // a v-model modifier) gets a field that locks again, which is safe.
  let pendingEcho: string | undefined

  function writeModel(value: string) {
    pendingEcho = value
    model.value = value
    // The parent has re-rendered by now; an echo that has not arrived will
    // not, so a later change to the same value is an external one again.
    nextTick(() => {
      if (pendingEcho === value)
        pendingEcho = undefined
    })
  }

  watch(model, value => {
    const isEcho = pendingEcho !== undefined && value === pendingEcho
    pendingEcho = undefined
    if (isEcho)
      return

    const isEmpty = !value
    isRevealed.value = isEmpty
    show.value = isEmpty
  }, { flush: 'sync' })

  // While hidden, the real value must never reach the DOM: the blur in
  // SensitiveInput.vue is purely cosmetic, and selecting or copying the input
  // would expose it.
  const displayValue = computed(() => {
    if (show.value)
      return model.value ?? ''

    return model.value
      ? 'Sensitive value hidden'
      : ''
  })

  async function ensureRevealedValue(): Promise<string> {
    if (isRevealed.value)
      return model.value ?? ''

    isLoading.value = true
    try {
      const value = await options.reveal()
      writeModel(value)
      isRevealed.value = true
      return value
    }
    finally {
      isLoading.value = false
    }
  }

  async function toggleShow() {
    if (!show.value && !isRevealed.value)
      await ensureRevealedValue()

    show.value = !show.value
  }

  async function getValueForCopy(): Promise<string> {
    return isRevealed.value
      ? (model.value ?? '')
      : await ensureRevealedValue()
  }

  function updateValue(value: string) {
    if (!show.value)
      return

    writeModel(value)
  }

  return {
    displayValue,
    ensureRevealedValue,
    getValueForCopy,
    isLoading,
    isRevealed,
    show,
    toggleShow,
    updateValue,
  }
}
