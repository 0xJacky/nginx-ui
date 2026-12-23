import { describe, expect, test } from 'bun:test'
import { fileOptions, InheritValue, OffValue, selectValue, toChange, usersOf } from '@/components/BasicAuth/options'

Object.assign(globalThis, {
  $gettext: (text: string, params: Record<string, string> = {}) =>
    text.replace(/%\{(\w+)\}/g, (_, key) => params[key]),
})

describe('basic auth options', () => {
  test('maps a block state to the select and back to a change', () => {
    expect(selectValue({ mode: 'file', slug: 'staff' })).toBe('staff')
    expect(toChange('staff', 1, 0)).toEqual({
      server: 1,
      location: 0,
      mode: 'file',
      slug: 'staff',
    })
    expect(toChange(selectValue({ mode: 'off' })!, 0)).toEqual({ server: 0, mode: 'off' })
    expect(toChange(selectValue({ mode: 'inherit' })!, 0, 2)).toEqual({ server: 0, location: 2, mode: 'inherit' })
    expect(selectValue({ mode: 'acme' })).toBe(OffValue)
  })

  test('directives Nginx UI does not manage have no value', () => {
    expect(selectValue({ mode: 'manual' })).toBeUndefined()
    expect(selectValue()).toBeUndefined()
  })

  test('keeps a file that no longer exists selectable', () => {
    const files = [
      { name: 'Staff', slug: 'staff' },
    ]
    expect(fileOptions(files, 'staff')).toEqual([
      { label: 'Staff', value: 'staff' },
    ])
    expect(fileOptions(files, 'gone')[1]).toEqual({ label: 'gone (missing)', value: 'gone' })
    expect(InheritValue).not.toBe(OffValue)
  })

  test('tells sites from other configuration files', () => {
    expect(usersOf([
      { site: 'app', file: 'sites-available/app' },
      { site: 'app', file: 'sites-available/app' },
      { site: '', file: 'conf.d/legacy.conf' },
    ])).toEqual({
      sites: ['app'],
      files: ['conf.d/legacy.conf'],
    })
  })
})
