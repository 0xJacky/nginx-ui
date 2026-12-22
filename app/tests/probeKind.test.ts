import { describe, expect, test } from 'bun:test'
import { createProbeKindOptions, probeKindLabel } from '../src/plugin/probeKind'

// Stand in for vue3-gettext: fill in the parameters and keep the English.
Object.assign(globalThis, {
  $gettext: (text: string, params: Record<string, string> = {}) => text.replace(/%\{(\w+)\}/g, (_, key) => params[key]),
})

const kinds = [
  { kind: 'plugin:tcp-banner', name: 'TCP banner', fields: [] },
]

describe('probe kind options', () => {
  test('starts with the built-in check', () => {
    expect(createProbeKindOptions(kinds, '', 'Built-in')).toEqual([
      { value: '', label: 'Built-in' },
      { value: 'plugin:tcp-banner', label: 'TCP banner' },
    ])
  })

  test('keeps the selected kind when its plugin is gone', () => {
    const options = createProbeKindOptions([], 'plugin:gone', 'Built-in')
    expect(options.map(option => option.value)).toEqual(['', 'plugin:gone'])
    expect(options[1].label).toBe('plugin:gone (unavailable)')
    expect(probeKindLabel(kinds, undefined, 'Built-in')).toBe('Built-in')
  })
})
