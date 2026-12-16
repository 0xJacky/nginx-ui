import type { ConfigurationField } from '../src/api/plugin'
import { describe, expect, test } from 'bun:test'
import { PROTECTED_VALUE_PLACEHOLDER } from '../src/api/settings'
import {
  clearConfigurationSecretValue,
  CONFIGURATION_SECRET_MASK,
  configurationFieldControl,
  configurationSecretBlankValue,
  configurationSecretControlLocked,
  configurationSecretControlLocks,
  configurationSecretDisplayValue,
  configurationSecretMaskVisible,
  configurationSecretMultiline,
  configurationSecretPlaceholder,
  configurationSecretRememberedValue,
  isConfigurationValueRedacted,
  updateConfigurationSecretValue,
} from '../src/components/PluginConfigForm/configFields'

Object.assign(globalThis, {
  $gettext: (text: string) => text,
})

describe('configurationFieldControl', () => {
  test('renders a redacted value as the masked input whatever its declared type', () => {
    expect(configurationFieldControl({ type: 'text' }, PROTECTED_VALUE_PLACEHOLDER)).toBe('secret')
    expect(configurationFieldControl({ type: 'textarea', secret: true }, PROTECTED_VALUE_PLACEHOLDER)).toBe('secret')
    expect(configurationFieldControl({ type: 'number' }, PROTECTED_VALUE_PLACEHOLDER)).toBe('secret')
    expect(configurationFieldControl({ type: 'bool' }, PROTECTED_VALUE_PLACEHOLDER)).toBe('secret')
  })

  test('keeps the declared control for a readable value and an untouched secret', () => {
    expect(configurationFieldControl({ type: 'bool' }, 'true')).toBe('bool')
    expect(configurationFieldControl({ type: 'number' }, '30')).toBe('number')
    expect(configurationFieldControl({ type: 'textarea' }, 'text')).toBe('textarea')
    expect(configurationFieldControl({ type: 'text', secret: true }, 'typed')).toBe('secret')
    expect(configurationFieldControl({}, 'abc')).toBe('text')
  })

  test('keeps the masked control for a latched field of any declared type', () => {
    expect(configurationFieldControl({ type: 'number' }, '2', true)).toBe('secret')
    expect(configurationFieldControl({ type: 'bool' }, 'true', true)).toBe('secret')
    expect(configurationFieldControl({ type: 'text' }, 'typed', true)).toBe('secret')
    expect(configurationFieldControl({ type: 'textarea' }, 'pasted', true)).toBe('secret')
    expect(configurationFieldControl({ type: 'number' }, '2', false)).toBe('number')
  })
})

describe('configurationSecretControlLocked', () => {
  test('latches a redacted field', () => {
    expect(configurationSecretControlLocked(false, PROTECTED_VALUE_PLACEHOLDER)).toBe(true)
    expect(configurationSecretControlLocked(true, PROTECTED_VALUE_PLACEHOLDER)).toBe(true)
  })

  test('stays latched across a replacement and an explicit clear', () => {
    expect(configurationSecretControlLocked(true, 'typed')).toBe(true)
    expect(configurationSecretControlLocked(true, '2')).toBe(true)
    expect(configurationSecretControlLocked(true, '')).toBe(true)
  })

  test('releases only on a model reset', () => {
    expect(configurationSecretControlLocked(true, undefined)).toBe(false)
  })

  test('never latches a value that was never redacted', () => {
    expect(configurationSecretControlLocked(false, 'typed')).toBe(false)
    expect(configurationSecretControlLocked(false, '')).toBe(false)
    expect(configurationSecretControlLocked(false, undefined)).toBe(false)
  })
})

describe('configurationSecretControlLocks', () => {
  test('latches a redacted field and keeps it through a replacement or clear', () => {
    const locks = configurationSecretControlLocks({}, { token: PROTECTED_VALUE_PLACEHOLDER })
    expect(locks).toEqual({ token: true })
    expect(configurationSecretControlLocks(locks, { token: 'typed' })).toEqual({ token: true })
    expect(configurationSecretControlLocks(locks, { token: '' })).toEqual({ token: true })
  })

  test('releases a latched field on a model reset', () => {
    expect(configurationSecretControlLocks({ token: true }, { token: undefined })).toEqual({})
    expect(configurationSecretControlLocks({ token: true }, {})).toEqual({})
  })

  test('keeps latching one field while an unrelated field stays unlocked', () => {
    expect(configurationSecretControlLocks({}, { token: PROTECTED_VALUE_PLACEHOLDER, count: '2' }))
      .toEqual({ token: true })
    expect(configurationSecretControlLocks({ token: true }, { token: 'typed', count: '3' }))
      .toEqual({ token: true })
  })

  test('never latches a value that was never redacted', () => {
    expect(configurationSecretControlLocks({}, { token: 'typed', count: '' })).toEqual({})
  })
})

// A target saved before the masked control existed can carry a redacted
// non-secret field such as a number. The first keystroke must keep the masked
// control: switching to AInputNumber would parse the partial number and drop
// the focus, so typing 2222 stored only 2.
describe('legacy masked field editing', () => {
  type FieldSpec = Pick<ConfigurationField, 'type' | 'secret'>

  // Runs every transition through configurationSecretControlLocks, the same
  // derivation the PluginConfigForm watcher uses, so this exercises the
  // component's lock state machine instead of a local copy of it. The
  // control decision below matches what the form would render after each edit.
  function editor(field: FieldSpec, initial: string | undefined) {
    const key = 'value'
    let model: Record<string, string | undefined> = { [key]: initial }
    let locks = configurationSecretControlLocks({}, model)

    function setModel(value: string | undefined) {
      model = { ...model, [key]: value }
      locks = configurationSecretControlLocks(locks, model)
    }

    return {
      control: () => configurationFieldControl(field, model[key], locks[key] ?? false),
      locked: () => locks[key] ?? false,
      type(value: string) {
        setModel(value)
      },
      clear() {
        setModel('')
      },
      reset() {
        setModel(undefined)
      },
    }
  }

  test('typing a masked number field prefix by prefix stays on the masked control', () => {
    const e = editor({ type: 'number' }, PROTECTED_VALUE_PLACEHOLDER)
    expect(e.control()).toBe('secret')
    for (const typed of ['2', '22', '222', '2222']) {
      e.type(typed)
      expect(e.locked()).toBe(true)
      expect(e.control()).toBe('secret')
    }
  })

  test('an explicit clear keeps the control and a model reset releases it', () => {
    const e = editor({ type: 'number' }, PROTECTED_VALUE_PLACEHOLDER)
    e.clear()
    expect(e.locked()).toBe(true)
    expect(e.control()).toBe('secret')
    e.reset()
    expect(e.locked()).toBe(false)
    expect(e.control()).toBe('number')
  })

  test('a readable value never latches the masked control', () => {
    const e = editor({ type: 'number' }, '30')
    expect(e.control()).toBe('number')
    e.type('301')
    expect(e.control()).toBe('number')
  })
})

// A textarea secret keeps the masked textarea after a paste, and the pasted
// PEM keeps every line break the single-line input used to drop.
describe('masked textarea secret editing', () => {
  test('a pasted multiline PEM stays masked, multiline and latched', () => {
    const field: ConfigurationField = {
      key: 'private_key',
      type: 'textarea',
      secret: true,
      display_name: 'Private key',
    }
    const pem = '-----BEGIN PRIVATE KEY-----\nabc\n-----END PRIVATE KEY-----\n'
    let model: string | undefined = PROTECTED_VALUE_PLACEHOLDER
    let locked = configurationSecretControlLocked(false, model)

    // An unfocused stored value hides behind the fixed mask of a textarea.
    expect(configurationFieldControl(field, model, locked)).toBe('secret')
    expect(configurationSecretMultiline(field)).toBe(true)
    expect(configurationSecretMaskVisible(model, false)).toBe(true)

    // The paste emits the whole multiline text; the latched masked textarea
    // shows and submits it with its line breaks intact.
    model = updateConfigurationSecretValue(model, pem)
    locked = configurationSecretControlLocked(locked, model)
    expect(configurationFieldControl(field, model, locked)).toBe('secret')
    expect(configurationSecretDisplayValue(model)).toBe(pem)
    expect(configurationSecretMaskVisible(model, true)).toBe(false)
  })
})

describe('configurationSecretMultiline', () => {
  test('renders a textarea field as a multi-line input, secret or not', () => {
    expect(configurationSecretMultiline({ type: 'textarea' })).toBe(true)
    expect(configurationSecretMultiline({ type: 'textarea', secret: true })).toBe(true)
  })

  test('keeps every other field single-line', () => {
    expect(configurationSecretMultiline({ type: 'text' })).toBe(false)
    expect(configurationSecretMultiline({ type: 'text', secret: true })).toBe(false)
    expect(configurationSecretMultiline({ type: 'number' })).toBe(false)
    expect(configurationSecretMultiline({ type: 'bool' })).toBe(false)
    expect(configurationSecretMultiline({})).toBe(false)
  })

  test('a masked textarea secret keeps a pasted multiline PEM verbatim', () => {
    const field = { type: 'textarea' as const, secret: true }
    const pem = '-----BEGIN PRIVATE KEY-----\nabc\n-----END PRIVATE KEY-----\n'
    // The stored value is masked, and the control reads as a textarea so the
    // paste keeps its line breaks instead of collapsing into one broken line.
    expect(configurationFieldControl(field, PROTECTED_VALUE_PLACEHOLDER)).toBe('secret')
    expect(configurationSecretMultiline(field)).toBe(true)
    expect(configurationSecretMaskVisible(PROTECTED_VALUE_PLACEHOLDER, false)).toBe(true)
    expect(updateConfigurationSecretValue(PROTECTED_VALUE_PLACEHOLDER, pem)).toBe(pem)
    expect(configurationSecretDisplayValue(pem)).toBe(pem)
  })
})

describe('isConfigurationValueRedacted', () => {
  test('matches only the redaction placeholder', () => {
    expect(isConfigurationValueRedacted(PROTECTED_VALUE_PLACEHOLDER)).toBe(true)
    expect(isConfigurationValueRedacted('')).toBe(false)
    expect(isConfigurationValueRedacted('typed')).toBe(false)
    expect(isConfigurationValueRedacted()).toBe(false)
  })
})

describe('configurationSecretDisplayValue', () => {
  test('keeps a redacted input empty so the mask never becomes its value', () => {
    expect(configurationSecretDisplayValue(PROTECTED_VALUE_PLACEHOLDER)).toBe('')
    expect(configurationSecretDisplayValue('typed')).toBe('typed')
    expect(configurationSecretDisplayValue()).toBeUndefined()
  })
})

describe('configurationSecretMaskVisible', () => {
  test('shows the overlay only for an unfocused redacted value', () => {
    expect(CONFIGURATION_SECRET_MASK).toBe('••••••••')
    expect(configurationSecretMaskVisible(PROTECTED_VALUE_PLACEHOLDER, false)).toBe(true)
    expect(configurationSecretMaskVisible(PROTECTED_VALUE_PLACEHOLDER, true)).toBe(false)
    expect(configurationSecretMaskVisible('typed', false)).toBe(false)
    expect(configurationSecretMaskVisible(undefined, false)).toBe(false)
  })
})

describe('configurationSecretPlaceholder', () => {
  test('a stored redacted value shows the mask instead of a hint', () => {
    expect(configurationSecretPlaceholder(PROTECTED_VALUE_PLACEHOLDER)).toBeUndefined()
  })

  test('an empty or blank field shows the normal hint and a value shows none', () => {
    expect(configurationSecretPlaceholder('')).toBe('Please enter')
    expect(configurationSecretPlaceholder('  ')).toBe('Please enter')
    expect(configurationSecretPlaceholder('typed')).toBeUndefined()
  })
})

describe('configurationSecretRememberedValue', () => {
  test('remembers a redacted value for the next native blank', () => {
    expect(configurationSecretRememberedValue(undefined, PROTECTED_VALUE_PLACEHOLDER))
      .toBe(PROTECTED_VALUE_PLACEHOLDER)
    expect(configurationSecretRememberedValue(PROTECTED_VALUE_PLACEHOLDER, PROTECTED_VALUE_PLACEHOLDER))
      .toBe(PROTECTED_VALUE_PLACEHOLDER)
  })

  test('keeps the memory across typing so typing then blanking restores it', () => {
    expect(configurationSecretRememberedValue(PROTECTED_VALUE_PLACEHOLDER, 'typed'))
      .toBe(PROTECTED_VALUE_PLACEHOLDER)
  })

  test('forgets it on an explicit clear and on a model reset', () => {
    expect(configurationSecretRememberedValue(PROTECTED_VALUE_PLACEHOLDER, ''))
      .toBeUndefined()
    expect(configurationSecretRememberedValue(PROTECTED_VALUE_PLACEHOLDER, undefined))
      .toBeUndefined()
  })

  test('a typed value without a remembered placeholder stays unremembered', () => {
    expect(configurationSecretRememberedValue(undefined, 'typed')).toBeUndefined()
  })
})

describe('updateConfigurationSecretValue', () => {
  test('a blank keeps the redacted placeholder instead of dropping the key', () => {
    expect(updateConfigurationSecretValue(PROTECTED_VALUE_PLACEHOLDER, '')).toBe(PROTECTED_VALUE_PLACEHOLDER)
    expect(updateConfigurationSecretValue(PROTECTED_VALUE_PLACEHOLDER, null)).toBe(PROTECTED_VALUE_PLACEHOLDER)
    expect(updateConfigurationSecretValue(PROTECTED_VALUE_PLACEHOLDER, undefined)).toBe(PROTECTED_VALUE_PLACEHOLDER)
  })

  test('a typed value replaces the placeholder', () => {
    expect(updateConfigurationSecretValue(PROTECTED_VALUE_PLACEHOLDER, 'typed')).toBe('typed')
    expect(updateConfigurationSecretValue('old', 'typed')).toBe('typed')
  })

  test('a blank of a typed or empty value sends the explicit empty string', () => {
    expect(updateConfigurationSecretValue('typed', '')).toBe('')
    expect(updateConfigurationSecretValue('', '')).toBe('')
    expect(updateConfigurationSecretValue(undefined, '')).toBe('')
  })
})

// The traversal below mimics the secret input of the deploy target editor:
// it remembers the stored placeholder while the model is redacted and turns a
// native blank into that placeholder, while only the clear control sends the
// explicit empty string. The serialized payload of the form must always keep
// the key, so the host can tell an untouched echo from an explicit clear.
describe('deploy target secret traversal', () => {
  function form() {
    let remembered: string | undefined
    let model: string | undefined

    // Mirrors the SecretInput watcher on props.value: a model change may
    // remember, keep or forget the stored placeholder.
    function setModel(value: string | undefined) {
      model = value
      remembered = configurationSecretRememberedValue(remembered, value)
    }

    return {
      hydrate(value: string) {
        setModel(value)
      },
      reset() {
        setModel(undefined)
      },
      // Models the form remounted through its key on a kind change: the model
      // value persists, and the secret input starts fresh with no remembered
      // placeholder of the previous kind.
      remount() {
        remembered = undefined
        setModel(model)
      },
      type(value: string) {
        setModel(updateConfigurationSecretValue(model, value))
      },
      blank() {
        setModel(updateConfigurationSecretValue(model, configurationSecretBlankValue(remembered)))
      },
      clear() {
        remembered = undefined
        setModel(clearConfigurationSecretValue())
      },
      payload() {
        return JSON.stringify({ api_token: model })
      },
      model: () => model,
    }
  }

  test('an untouched placeholder echo keeps the key', () => {
    const f = form()
    f.hydrate(PROTECTED_VALUE_PLACEHOLDER)
    expect(f.model()).toBe(PROTECTED_VALUE_PLACEHOLDER)
    expect(f.payload()).toBe(`{"api_token":"${PROTECTED_VALUE_PLACEHOLDER}"}`)
  })

  test('a typed replacement replaces the stored value', () => {
    const f = form()
    f.hydrate(PROTECTED_VALUE_PLACEHOLDER)
    f.type('new-credential')
    expect(f.model()).toBe('new-credential')
    expect(f.payload()).toBe('{"api_token":"new-credential"}')
  })

  test('a native blank after typing yields the remembered placeholder, not an omitted key', () => {
    const f = form()
    f.hydrate(PROTECTED_VALUE_PLACEHOLDER)
    f.type('new-credential')
    f.blank()
    expect(f.model()).toBe(PROTECTED_VALUE_PLACEHOLDER)
    expect(Object.hasOwn(JSON.parse(f.payload()), 'api_token')).toBe(true)
  })

  test('a kind change remount forgets the old placeholder while the typed value stays', () => {
    const f = form()
    f.hydrate(PROTECTED_VALUE_PLACEHOLDER)
    f.type('new-credential')
    // The editor keys PluginConfigForm by target kind, so a kind change that
    // still declares this key remounts the secret input: the typed model value
    // persists and a later native blank is an explicit clear instead of the
    // previous kind's placeholder. The repository has no component mount test,
    // so this models the remount with the same helpers the component uses.
    f.remount()
    f.blank()
    expect(f.model()).toBe('')
    expect(f.payload()).toBe('{"api_token":""}')
  })

  test('an explicit clear yields an empty string and the payload contains the key', () => {
    const f = form()
    f.hydrate(PROTECTED_VALUE_PLACEHOLDER)
    f.clear()
    expect(f.model()).toBe('')
    expect(f.payload()).toBe('{"api_token":""}')
  })

  test('a blank after an explicit clear stays an explicit clear', () => {
    const f = form()
    f.hydrate(PROTECTED_VALUE_PLACEHOLDER)
    f.clear()
    f.blank()
    expect(f.model()).toBe('')
    expect(f.payload()).toBe('{"api_token":""}')
  })

  test('a model reset after a kind change forgets the stale placeholder', () => {
    const f = form()
    f.hydrate(PROTECTED_VALUE_PLACEHOLDER)
    // Sanitization drops the key the new kind does not carry, so the model
    // resets to undefined even before the kind remounts the form.
    f.reset()
    f.type('replacement-credential')
    f.blank()
    expect(f.model()).toBe('')
    expect(f.payload()).toBe('{"api_token":""}')
  })

  test('a blank of a field without a stored value sends the explicit empty string', () => {
    const f = form()
    f.hydrate('')
    f.blank()
    expect(f.model()).toBe('')
    expect(Object.hasOwn(JSON.parse(f.payload()), 'api_token')).toBe(true)
  })

  test('a typed value after an explicit clear replaces the empty string', () => {
    const f = form()
    f.hydrate(PROTECTED_VALUE_PLACEHOLDER)
    f.clear()
    f.type('new-credential')
    expect(f.model()).toBe('new-credential')
  })
})
