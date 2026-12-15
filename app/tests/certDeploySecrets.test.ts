import { describe, expect, test } from 'bun:test'
import { PROTECTED_VALUE_PLACEHOLDER } from '../src/api/settings'
import {
  clearConfigurationSecretValue,
  CONFIGURATION_SECRET_MASK,
  configurationFieldControl,
  configurationSecretBlankValue,
  configurationSecretDisplayValue,
  configurationSecretMaskVisible,
  configurationSecretPlaceholder,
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

    return {
      hydrate(value: string) {
        model = value
        remembered = isConfigurationValueRedacted(value)
          ? value
          : undefined
      },
      type(value: string) {
        model = updateConfigurationSecretValue(model, value)
      },
      blank() {
        model = updateConfigurationSecretValue(model, configurationSecretBlankValue(remembered))
      },
      clear() {
        remembered = undefined
        model = clearConfigurationSecretValue()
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
