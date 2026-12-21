import type { Ref } from 'vue'
import { computed, nextTick, onScopeDispose, ref, watch } from 'vue'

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
  // Counts the changes of the bound value that did not come from the field,
  // such as a load or a switch to another record. A reveal belongs to the
  // value it was started for: if this moved while it waited for 2FA and the
  // request, its result is dropped, or it would land in the next record.
  let externalChanges = 0
  // The reveal in flight for the current value, shared by every click.
  let pendingReveal: Promise<string | undefined> | undefined

  function markExternalChange() {
    externalChanges++
    pendingReveal = undefined
    isLoading.value = false
  }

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

    markExternalChange()
    const isEmpty = !value
    isRevealed.value = isEmpty
    show.value = isEmpty
  }, { flush: 'sync' })

  // An unmounted field, such as one keyed by a record that is gone, drops
  // the reveal it was waiting for.
  onScopeDispose(markExternalChange, true)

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

  async function reveal(changes: number): Promise<string | undefined> {
    const value = await options.reveal()
    if (changes !== externalChanges)
      return undefined

    writeModel(value)
    isRevealed.value = true
    return value
  }

  // Resolves to undefined when the bound value changed before the stored one
  // arrived: the field then shows, and must keep, the new value.
  async function ensureRevealedValue(): Promise<string | undefined> {
    if (isRevealed.value)
      return model.value ?? ''

    if (!pendingReveal) {
      const current = reveal(externalChanges).finally(() => {
        if (pendingReveal === current) {
          pendingReveal = undefined
          isLoading.value = false
        }
      })
      pendingReveal = current
      isLoading.value = true
    }
    return pendingReveal
  }

  async function toggleShow() {
    if (show.value) {
      show.value = false
      return
    }

    if (!isRevealed.value) {
      const changes = externalChanges
      await ensureRevealedValue()
      // Show only the value that was revealed, never one that replaced it.
      if (changes !== externalChanges)
        return
    }
    show.value = true
  }

  async function getValueForCopy(): Promise<string | undefined> {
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
