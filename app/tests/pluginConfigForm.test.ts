import type { ConfigurationField } from '../src/api/plugin'
import { describe, expect, test } from 'bun:test'
import { PROTECTED_VALUE_PLACEHOLDER } from '../src/api/settings'
import {
  configurationFieldControl,
  configurationSecretControlLocks,
  isConfigurationFieldEmpty,
  isConfigurationListValue,
  parseConfigurationList,
  serializeConfigurationList,
  updateConfigurationList,
} from '../src/components/PluginConfigForm/configFields'

describe('parseConfigurationList', () => {
  test('keeps string items of a JSON array', () => {
    expect(parseConfigurationList('["a","b"]')).toEqual(['a', 'b'])
    expect(parseConfigurationList('[1,"a",null]')).toEqual(['a'])
  })

  test('renders absent, malformed and non-array values as no rows', () => {
    expect(parseConfigurationList()).toEqual([])
    expect(parseConfigurationList('')).toEqual([])
    expect(parseConfigurationList('abc')).toEqual([])
    expect(parseConfigurationList('{}')).toEqual([])
    expect(parseConfigurationList('null')).toEqual([])
  })
})

describe('serializeConfigurationList', () => {
  test('stores the rows as a JSON array string', () => {
    expect(serializeConfigurationList(['a', 'b'])).toBe('["a","b"]')
    expect(serializeConfigurationList([''])).toBe('[""]')
  })

  test('returns undefined for an empty list so the key is deleted', () => {
    expect(serializeConfigurationList([])).toBeUndefined()
  })
})

describe('isConfigurationFieldEmpty', () => {
  test('treats a blank value as empty whatever the type', () => {
    expect(isConfigurationFieldEmpty('text', '')).toBe(true)
    expect(isConfigurationFieldEmpty('text', ' ')).toBe(true)
    expect(isConfigurationFieldEmpty('list', '')).toBe(true)
    expect(isConfigurationFieldEmpty(undefined, undefined)).toBe(true)
  })

  test('keeps non-blank scalar values', () => {
    expect(isConfigurationFieldEmpty('text', 'a')).toBe(false)
    expect(isConfigurationFieldEmpty('number', '0')).toBe(false)
    expect(isConfigurationFieldEmpty('bool', 'false')).toBe(false)
  })

  test('treats a list without a non-blank string as empty', () => {
    expect(isConfigurationFieldEmpty('list', '[]')).toBe(true)
    expect(isConfigurationFieldEmpty('list', '[""]')).toBe(true)
    expect(isConfigurationFieldEmpty('list', '[" "]')).toBe(true)
    expect(isConfigurationFieldEmpty('list', 'null')).toBe(true)
    expect(isConfigurationFieldEmpty('list', '[1]')).toBe(true)
  })

  test('keeps a list with a non-blank string and leaves malformed values to the plugin', () => {
    expect(isConfigurationFieldEmpty('list', '["a"]')).toBe(false)
    expect(isConfigurationFieldEmpty('list', '["a",""]')).toBe(false)
    expect(isConfigurationFieldEmpty('list', 'abc')).toBe(false)
    expect(isConfigurationFieldEmpty('list', '{}')).toBe(false)
  })
})

describe('isConfigurationListValue', () => {
  test('accepts an absent or blank value as an empty list', () => {
    expect(isConfigurationListValue()).toBe(true)
    expect(isConfigurationListValue('')).toBe(true)
    expect(isConfigurationListValue(' ')).toBe(true)
  })

  test('accepts a JSON array', () => {
    expect(isConfigurationListValue('[]')).toBe(true)
    expect(isConfigurationListValue('["a","b"]')).toBe(true)
  })

  test('rejects a non-array or malformed string, which is opaque to the form', () => {
    expect(isConfigurationListValue(PROTECTED_VALUE_PLACEHOLDER)).toBe(false)
    expect(isConfigurationListValue('abc')).toBe(false)
    expect(isConfigurationListValue('{}')).toBe(false)
    expect(isConfigurationListValue('null')).toBe(false)
    expect(isConfigurationListValue('"a"')).toBe(false)
  })

  test('rejects a JSON array holding a non-string item, which is opaque to the form', () => {
    expect(isConfigurationListValue('["a",1]')).toBe(false)
    expect(isConfigurationListValue('[1]')).toBe(false)
    expect(isConfigurationListValue('["a",null]')).toBe(false)
    expect(isConfigurationListValue('[true,false]')).toBe(false)
  })
})

describe('configurationFieldControl', () => {
  const field = (type: 'text' | 'textarea' | 'number' | 'bool' | 'list', secret = false) => ({
    key: 'value',
    type,
    display_name: 'Value',
    secret,
  })

  test('uses the list control for a valid list value', () => {
    expect(configurationFieldControl(field('list'), '["a","b"]')).toBe('list')
  })

  test('uses the list control for absent, blank and empty-list values', () => {
    expect(configurationFieldControl(field('list'))).toBe('list')
    expect(configurationFieldControl(field('list'), '')).toBe('list')
    expect(configurationFieldControl(field('list'), '[]')).toBe('list')
    expect(configurationFieldControl(field('list', true), '[]')).toBe('list')
  })

  test('falls back to text or secret for an opaque value, which must stay verbatim', () => {
    expect(configurationFieldControl(field('list'), PROTECTED_VALUE_PLACEHOLDER)).toBe('secret')
    expect(configurationFieldControl(field('list', true), PROTECTED_VALUE_PLACEHOLDER)).toBe('secret')
    expect(configurationFieldControl(field('list'), 'abc')).toBe('text')
    expect(configurationFieldControl(field('list'), '{}')).toBe('text')
    expect(configurationFieldControl(field('list', true), 'abc')).toBe('secret')
  })

  test('falls back to text or secret for a mixed array, which must stay verbatim', () => {
    expect(configurationFieldControl(field('list'), '["a",1]')).toBe('text')
    expect(configurationFieldControl(field('list', true), '["a",1]')).toBe('secret')
  })

  test('keeps the normal type precedence for non-list fields', () => {
    expect(configurationFieldControl(field('text'), 'abc')).toBe('text')
    expect(configurationFieldControl(field('text', true), 'abc')).toBe('secret')
    expect(configurationFieldControl(field('number'), 'abc')).toBe('number')
    expect(configurationFieldControl(field('bool'), 'false')).toBe('bool')
    expect(configurationFieldControl(field('textarea'), 'abc')).toBe('textarea')
    expect(configurationFieldControl(field('textarea', true), 'abc')).toBe('textarea')
  })
})

describe('updateConfigurationList', () => {
  test('stores rows as one JSON array string', () => {
    expect(updateConfigurationList(undefined, ['a', 'b'])).toBe('["a","b"]')
    expect(updateConfigurationList('[]', ['a'])).toBe('["a"]')
    expect(updateConfigurationList('["old"]', ['new'])).toBe('["new"]')
  })

  test('deletes the key for zero rows of a list value', () => {
    expect(updateConfigurationList(undefined, [])).toBeUndefined()
    expect(updateConfigurationList('', [])).toBeUndefined()
    expect(updateConfigurationList('[]', [])).toBeUndefined()
    expect(updateConfigurationList('["a"]', [])).toBeUndefined()
  })

  test('preserves an opaque value verbatim instead of deleting it', () => {
    expect(updateConfigurationList('__NGINX_UI_REDACTED__', [])).toBe('__NGINX_UI_REDACTED__')
    expect(updateConfigurationList('abc', [])).toBe('abc')
    expect(updateConfigurationList('{}', [])).toBe('{}')
  })

  test('preserves a mixed array verbatim instead of deleting it', () => {
    expect(updateConfigurationList('["a",1]', [])).toBe('["a",1]')
    expect(updateConfigurationList('[1]', [])).toBe('[1]')
  })

  test('keeps an explicit clear when the rows of a stored secret list end empty', () => {
    expect(updateConfigurationList('', [], true)).toBe('')
    expect(updateConfigurationList('[]', [], true)).toBe('')
    expect(updateConfigurationList('["a"]', [], true)).toBe('')
    // Clear, add rows, remove them again: the key must stay present as the
    // explicit clear so a save does not omit a masked stored value.
    expect(updateConfigurationList(updateConfigurationList('', ['a'], true), [], true)).toBe('')
  })

  test('keeps an opaque value verbatim even with the explicit clear', () => {
    expect(updateConfigurationList(PROTECTED_VALUE_PLACEHOLDER, [], true)).toBe(PROTECTED_VALUE_PLACEHOLDER)
    expect(updateConfigurationList('abc', [], true)).toBe('abc')
    expect(updateConfigurationList('{}', [], true)).toBe('{}')
  })

  test('deletes an emptied list for a caller that did not opt into the explicit clear', () => {
    expect(updateConfigurationList('', [], false)).toBeUndefined()
    expect(updateConfigurationList('["a"]', [], false)).toBeUndefined()
  })
})

// A stored secret list reads back as the redaction placeholder and renders as
// the masked input, which cannot edit rows. Clear is the way back to the list
// editor: it must release the latch of that field alone, so the form renders
// the list control with zero rows and a save carries the explicit clear. Every
// other masked field keeps its latch, and the type-agnostic latch keeps the
// #2228 behavior for non-list fields.
describe('cleared secret list field', () => {
  const listField = (key: string): ConfigurationField => ({
    key,
    type: 'list',
    secret: true,
    display_name: key,
  })

  const secretField = (key: string): ConfigurationField => ({
    key,
    type: 'text',
    secret: true,
    display_name: key,
  })

  // Runs every transition through the same pure helpers the form uses: the
  // lock derivation with the field declarations, the control decision, and
  // the explicit-clear list update. The repository has no component mount
  // harness, so this state machine stands in for it.
  function editor(fields: ConfigurationField[], initial: Record<string, string | undefined>) {
    let model = { ...initial }
    let locks = configurationSecretControlLocks({}, model, fields)

    function setModel(next: Record<string, string | undefined>) {
      model = {
        ...model,
        ...next,
      }
      locks = configurationSecretControlLocks(locks, model, fields)
    }

    return {
      value: (key: string) => model[key],
      locked: (key: string) => locks[key] ?? false,
      control: (key: string) => {
        const field = fields.find(item => item.key === key)
        if (!field)
          throw new Error(`unknown field ${key}`)
        return configurationFieldControl(field, model[key], locks[key] ?? false)
      },
      clear(key: string) {
        setModel({ [key]: '' })
      },
      setList(key: string, rows: string[]) {
        setModel({
          [key]: updateConfigurationList(model[key], rows, true),
        })
      },
      reset(key: string) {
        setModel({ [key]: undefined })
      },
      type(key: string, value: string) {
        setModel({ [key]: value })
      },
    }
  }

  test('a saved secret list latches the masked control until Clear', () => {
    const e = editor([
      listField('endpoints'),
    ], { endpoints: PROTECTED_VALUE_PLACEHOLDER })
    expect(e.locked('endpoints')).toBe(true)
    expect(e.control('endpoints')).toBe('secret')
  })

  test('Clear releases the list field and brings the list editor back with zero rows', () => {
    const fields = [
      listField('endpoints'),
      listField('mirrors'),
      secretField('api_token'),
    ]
    const e = editor(fields, {
      endpoints: PROTECTED_VALUE_PLACEHOLDER,
      mirrors: PROTECTED_VALUE_PLACEHOLDER,
      api_token: PROTECTED_VALUE_PLACEHOLDER,
    })

    e.clear('endpoints')

    // Only the cleared list field loses its latch; the other masked fields,
    // including the other list and the non-list secret, stay masked.
    expect(e.locked('endpoints')).toBe(false)
    expect(e.control('endpoints')).toBe('list')
    expect(parseConfigurationList(e.value('endpoints'))).toEqual([])
    expect(e.locked('mirrors')).toBe(true)
    expect(e.control('mirrors')).toBe('secret')
    expect(e.locked('api_token')).toBe(true)
    expect(e.control('api_token')).toBe('secret')
  })

  test('the cleared key stays present as the explicit clear a save can send', () => {
    const e = editor([
      listField('endpoints'),
    ], { endpoints: PROTECTED_VALUE_PLACEHOLDER })
    e.clear('endpoints')
    expect(e.value('endpoints')).toBe('')
    expect(isConfigurationFieldEmpty('list', e.value('endpoints'))).toBe(true)

    // The user then edits rows in the editor the Clear brought back.
    e.setList('endpoints', ['a', 'b'])
    expect(e.value('endpoints')).toBe('["a","b"]')
    expect(e.control('endpoints')).toBe('list')

    // Removing every row again keeps the explicit clear instead of deleting
    // the key, so a save does not fail on an omitted masked stored value.
    e.setList('endpoints', [])
    expect(e.value('endpoints')).toBe('')
    expect(e.control('endpoints')).toBe('list')
  })

  test('a latched list with a typed list stays masked', () => {
    const e = editor([
      listField('endpoints'),
    ], { endpoints: PROTECTED_VALUE_PLACEHOLDER })
    e.type('endpoints', '["a"]')
    expect(e.locked('endpoints')).toBe(true)
    expect(e.control('endpoints')).toBe('secret')
  })

  test('a model reset releases the list latch even without Clear', () => {
    const e = editor([
      listField('endpoints'),
    ], { endpoints: PROTECTED_VALUE_PLACEHOLDER })
    e.reset('endpoints')
    expect(e.locked('endpoints')).toBe(false)
    expect(e.control('endpoints')).toBe('list')
  })

  test('a non-list secret stays masked after Clear, as #2228 requires', () => {
    const e = editor([
      secretField('api_token'),
    ], { api_token: PROTECTED_VALUE_PLACEHOLDER })
    e.clear('api_token')
    expect(e.locked('api_token')).toBe(true)
    expect(e.control('api_token')).toBe('secret')
  })
})
