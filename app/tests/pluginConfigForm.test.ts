import { describe, expect, test } from 'bun:test'
import { PROTECTED_VALUE_PLACEHOLDER } from '../src/api/settings'
import {
  configurationFieldControl,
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
})
