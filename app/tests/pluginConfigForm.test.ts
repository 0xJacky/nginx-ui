import { readFileSync } from 'node:fs'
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

// The repository has no component mount harness (no @vue/test-utils), so this
// merge-resolution guard reads the SFC as text. It fails a bad merge that
// restores a raw field.type === 'list' branch, or an onList that deletes the
// key through serializeConfigurationList regardless of the stored value.
const pluginConfigFormSource = readFileSync(
  new URL('../src/components/PluginConfigForm/PluginConfigForm.vue', import.meta.url),
  'utf-8',
)

// Strip comments first: the SFC comments name the forbidden raw list branch and
// must not satisfy (or break) a match.
function withoutComments(text: string): string {
  return text
    .replace(/<!--[\s\S]*?-->/g, '')
    .replace(/\/\*[\s\S]*?\*\//g, '')
    .replace(/\/\/[^\n]*/g, '')
}

const pluginConfigFormCode = withoutComments(pluginConfigFormSource)
const pluginConfigFormTemplate = pluginConfigFormCode.match(/<template>([\s\S]*)<\/template>/)?.[1] ?? ''

describe('PluginConfigForm source contract', () => {
  test('does not restore a raw list type branch', () => {
    expect(pluginConfigFormCode).not.toMatch(/field\.type\s*===\s*['"]list['"]/)

    const branches = Array.from(
      pluginConfigFormTemplate.matchAll(/v-(?:else-)?if\s*=\s*(["'])([\s\S]*?)\1/g),
      match => match[2],
    )
    expect(branches.length).toBeGreaterThanOrEqual(5)

    for (const condition of branches) {
      // Every branch must route its decision through controlOf(field); a raw
      // field type check would bypass the redacted-value fallback in configFields.
      expect(condition).not.toMatch(/field\.type/)
      expect(condition).toMatch(/controlOf\(field\)/)
    }

    for (const control of [
      'bool',
      'number',
      'textarea',
      'list',
      'secret',
    ]) {
      expect(pluginConfigFormTemplate).toMatch(
        new RegExp(`controlOf\\(field\\)\\s*===\\s*['"]${control}['"]`),
      )
    }
  })

  test('wires the list editor through onList and updateConfigurationList', () => {
    expect(pluginConfigFormCode).toMatch(/import\s*\{[^}]*\bupdateConfigurationList\b[^}]*\}\s*from\s*['"]\.\/configFields['"]/)
    expect(pluginConfigFormCode).toMatch(/updateConfigurationList\s*\(/)
    // Unconditional key deletion would come back through serializeConfigurationList.
    expect(pluginConfigFormCode).not.toMatch(/serializeConfigurationList\s*\(/)
    expect(pluginConfigFormTemplate).toMatch(/onList\(field\.key/)
  })

  test('binds parseConfigurationList only in the guarded list editor', () => {
    const parseCalls = pluginConfigFormCode.match(/parseConfigurationList\s*\(/g) ?? []
    expect(parseCalls).toHaveLength(1)

    const listEditor = pluginConfigFormCode.match(/<ListFieldInput[\s\S]*?(?:\/>|<\/ListFieldInput>)/)?.[0] ?? ''
    expect(listEditor).not.toBe('')
    expect(listEditor).toMatch(/controlOf\(field\)\s*===\s*['"]list['"]/)
    expect(listEditor).toMatch(/parseConfigurationList\s*\(/)
  })
})
