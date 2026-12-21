import type { Ref } from 'vue'
import { computed, ref, watch } from 'vue'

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
  let updatingInternally = false

  function writeModel(value: string) {
    updatingInternally = true
    try {
      model.value = value
    }
    finally {
      updatingInternally = false
    }
  }

  watch(model, value => {
    if (updatingInternally)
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
