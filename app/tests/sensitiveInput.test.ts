import { describe, expect, test } from 'bun:test'
import { ref } from 'vue'
import { PROTECTED_VALUE_PLACEHOLDER } from '../src/api/settings'
import { useSensitiveInput } from '../src/components/SensitiveString/useSensitiveInput'

describe('useSensitiveInput', () => {
  test('starts unlocked when empty and allows typing without revealing', async () => {
    const model = ref<string | undefined>('')
    let revealCalls = 0
    const state = useSensitiveInput(model, {
      reveal: async () => {
        revealCalls++
        return 'from-server'
      },
    })

    expect(state.show.value).toBe(true)
    expect(state.isRevealed.value).toBe(true)
    expect(state.displayValue.value).toBe('')

    state.updateValue('kid-123')
    expect(model.value).toBe('kid-123')
    expect(state.displayValue.value).toBe('kid-123')
    expect(revealCalls).toBe(0)

    await state.toggleShow()
    expect(state.show.value).toBe(false)
    expect(state.displayValue.value).toBe('Sensitive value hidden')

    await state.toggleShow()
    expect(state.show.value).toBe(true)
    expect(state.displayValue.value).toBe('kid-123')
    expect(model.value).toBe('kid-123')
    expect(revealCalls).toBe(0)
  })

  test('starts locked for stored or redacted values and allows editing and clearing after reveal', async () => {
    for (const initial of ['stored-secret', PROTECTED_VALUE_PLACEHOLDER]) {
      const model = ref<string | undefined>(initial)
      let revealCalls = 0
      const state = useSensitiveInput(model, {
        reveal: async () => {
          revealCalls++
          return 'real-secret'
        },
      })

      expect(state.show.value).toBe(false)
      expect(state.isRevealed.value).toBe(false)
      expect(state.displayValue.value).toBe('Sensitive value hidden')

      state.updateValue('ignored-while-hidden')
      expect(model.value).toBe(initial)

      await state.toggleShow()
      expect(revealCalls).toBe(1)
      expect(state.show.value).toBe(true)
      expect(state.isRevealed.value).toBe(true)
      expect(model.value).toBe('real-secret')
      expect(state.displayValue.value).toBe('real-secret')

      state.updateValue('updated-secret')
      expect(model.value).toBe('updated-secret')
      expect(state.displayValue.value).toBe('updated-secret')

      state.updateValue('')
      expect(model.value).toBe('')
      expect(state.displayValue.value).toBe('')
    }
  })

  test('locks synchronously on external load and unlocks when reset to empty', () => {
    const model = ref<string | undefined>('')
    const state = useSensitiveInput(model, {
      reveal: async () => 'server-secret',
    })

    expect(state.show.value).toBe(true)
    expect(state.isRevealed.value).toBe(true)

    model.value = 'server-secret'
    expect(state.show.value).toBe(false)
    expect(state.isRevealed.value).toBe(false)
    expect(state.displayValue.value).toBe('Sensitive value hidden')

    model.value = ''
    expect(state.show.value).toBe(true)
    expect(state.isRevealed.value).toBe(true)
    expect(state.displayValue.value).toBe('')

    model.value = PROTECTED_VALUE_PLACEHOLDER
    expect(state.show.value).toBe(false)
    expect(state.isRevealed.value).toBe(false)
    expect(state.displayValue.value).toBe('Sensitive value hidden')
  })

  test('copies unrevealed values without unhiding and copies edited values without re-revealing', async () => {
    const model = ref<string | undefined>(PROTECTED_VALUE_PLACEHOLDER)
    let revealCalls = 0
    const state = useSensitiveInput(model, {
      reveal: async () => {
        revealCalls++
        return 'secret-token'
      },
    })

    expect(await state.getValueForCopy()).toBe('secret-token')
    expect(revealCalls).toBe(1)
    expect(state.show.value).toBe(false)
    expect(state.isRevealed.value).toBe(true)

    await state.toggleShow()
    expect(revealCalls).toBe(1)
    expect(state.show.value).toBe(true)

    state.updateValue('edited-token')
    expect(await state.getValueForCopy()).toBe('edited-token')
    expect(revealCalls).toBe(1)
  })
})
