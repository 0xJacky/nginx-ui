import { afterEach, beforeEach, describe, expect, test } from 'bun:test'
import gettext from '@/gettext'
import {
  registerPluginTranslations,
  setHostTranslations,
  unregisterPluginTranslations,
} from '@/plugin/translations'

const originalLocale = gettext.current

function translations(locale: string): Record<string, string> | undefined {
  return gettext.translations[locale] as Record<string, string> | undefined
}

function useLocale(locale: string) {
  gettext.current = locale
  return locale
}

beforeEach(() => {
  gettext.current = 'en'
})

afterEach(() => {
  gettext.current = originalLocale
})

describe('plugin translations', () => {
  test('host UI strings win over plugin layers', () => {
    const locale = useLocale('test_host_wins')

    registerPluginTranslations('test.host-wins', locale, { Save: 'plugin', Custom: 'plugin custom' })
    setHostTranslations(locale, { Save: '保存' })

    expect(translations(locale)).toEqual({ Save: '保存', Custom: 'plugin custom' })
  })

  test('plugin keys survive a host catalog load, e.g. after a language switch', () => {
    const locale = useLocale('test_language_switch')

    // A plugin registers its layer, then the host loads the language catalog.
    registerPluginTranslations('test.language-switch', locale, { Custom: 'custom text' })
    setHostTranslations(locale, { Save: '保存' })

    expect(translations(locale)).toEqual({ Save: '保存', Custom: 'custom text' })
  })

  test('the lowest plugin id wins regardless of registration order', () => {
    const firstLocale = useLocale('test_precedence_first')
    setHostTranslations(firstLocale, {})

    registerPluginTranslations('zz-plugin', firstLocale, { Shared: 'zz' })
    registerPluginTranslations('aa-plugin', firstLocale, { Shared: 'aa' })

    expect(translations(firstLocale)).toEqual({ Shared: 'aa' })

    const secondLocale = useLocale('test_precedence_second')
    setHostTranslations(secondLocale, {})

    registerPluginTranslations('aa-plugin', secondLocale, { Shared: 'aa' })
    registerPluginTranslations('zz-plugin', secondLocale, { Shared: 'zz' })

    expect(translations(secondLocale)).toEqual({ Shared: 'aa' })
  })

  test('unregister removes the plugin layer and reveals the next source', () => {
    const locale = useLocale('test_unregister')
    setHostTranslations(locale, { OnlyHost: 'host value' })

    registerPluginTranslations('aa-plugin', locale, { Shared: 'aa' })
    registerPluginTranslations('zz-plugin', locale, { Shared: 'zz', Custom: 'zz custom' })
    expect(translations(locale)).toEqual({ Shared: 'aa', Custom: 'zz custom', OnlyHost: 'host value' })

    unregisterPluginTranslations('aa-plugin')
    expect(translations(locale)).toEqual({ Shared: 'zz', Custom: 'zz custom', OnlyHost: 'host value' })

    unregisterPluginTranslations('zz-plugin')
    expect(translations(locale)).toEqual({ OnlyHost: 'host value' })
  })

  test('English registrations are ignored', () => {
    const before = gettext.translations.en

    registerPluginTranslations('test.english', 'en', { Save: 'not used' })
    setHostTranslations('en', { Save: 'not used either' })

    expect(gettext.translations.en).toBe(before)
  })

  test('plugin-only content is not applied before a host catalog exists', () => {
    const locale = useLocale('test_no_host')

    registerPluginTranslations('test.no-host', locale, { Custom: 'custom text' })
    expect(translations(locale)).toBeUndefined()

    setHostTranslations(locale, {})
    expect(translations(locale)).toEqual({ Custom: 'custom text' })
  })

  test('empty translations do not override a non-empty one', () => {
    const hostEmptyLocale = useLocale('test_empty_host')
    setHostTranslations(hostEmptyLocale, {})
    registerPluginTranslations('test.empty-host', hostEmptyLocale, { Shared: 'plugin', Custom: 'plugin custom' })

    // An empty host entry reveals the plugin layer instead of blanking it.
    setHostTranslations(hostEmptyLocale, { Shared: '', Custom: '' })
    expect(translations(hostEmptyLocale)).toEqual({ Shared: 'plugin', Custom: 'plugin custom' })

    const pluginEmptyLocale = useLocale('test_empty_plugin')
    setHostTranslations(pluginEmptyLocale, { Shared: 'host' })

    // An empty plugin entry falls back to the host translation.
    registerPluginTranslations('test.empty-plugin', pluginEmptyLocale, { Shared: '' })
    expect(translations(pluginEmptyLocale)).toEqual({ Shared: 'host' })
  })
})
