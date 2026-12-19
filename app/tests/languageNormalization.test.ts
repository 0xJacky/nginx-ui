import { describe, expect, test } from 'bun:test'
import { getBrowserLanguage, normalizeLanguageCode } from '../src/lib/helper/i18n'

describe('normalizeLanguageCode', () => {
  test('canonicalizes the BCP-47 tags that used to miss the catalogs', () => {
    expect(normalizeLanguageCode('zh-CN')).toBe('zh_CN')
    expect(normalizeLanguageCode('zh-Hans')).toBe('zh_CN')
    expect(normalizeLanguageCode('zh-TW')).toBe('zh_TW')
    expect(normalizeLanguageCode('zh-Hant')).toBe('zh_TW')
    expect(normalizeLanguageCode('en-US')).toBe('en')
    expect(normalizeLanguageCode('pt-BR')).toBe('pt_PT')
    expect(normalizeLanguageCode('de-DE')).toBe('de_DE')
    expect(normalizeLanguageCode('fr-FR')).toBe('fr_FR')
    expect(normalizeLanguageCode('sv-SE')).toBe('sv_SE')
    expect(normalizeLanguageCode('sv-FI')).toBe('sv_SE')
    expect(normalizeLanguageCode('es-MX')).toBe('es')
  })

  test('resolves script plus region Chinese tags by their subtags', () => {
    expect(normalizeLanguageCode('zh-Hant-TW')).toBe('zh_TW')
    expect(normalizeLanguageCode('zh-Hant-HK')).toBe('zh_TW')
    expect(normalizeLanguageCode('zh-Hans-CN')).toBe('zh_CN')
  })

  test('keeps exact catalog codes stable', () => {
    for (const code of [
      'en',
      'zh_CN',
      'zh_TW',
      'fr_FR',
      'es',
      'de_DE',
      'ru_RU',
      'vi_VN',
      'ko_KR',
      'tr_TR',
      'ar',
      'uk_UA',
      'ja_JP',
      'pt_PT',
      'it_IT',
      'sv_SE',
    ])
      expect(normalizeLanguageCode(code)).toBe(code)
  })

  test('handles casing, whitespace and underscores like separators', () => {
    expect(normalizeLanguageCode(' ZH-cn ')).toBe('zh_CN')
    expect(normalizeLanguageCode('ZH_tw')).toBe('zh_TW')
    expect(normalizeLanguageCode('EN_us')).toBe('en')
  })

  test('returns an empty string for unknown or empty values', () => {
    expect(normalizeLanguageCode()).toBe('')
    expect(normalizeLanguageCode('')).toBe('')
    expect(normalizeLanguageCode('   ')).toBe('')
    expect(normalizeLanguageCode('xx-YY')).toBe('')
  })
})

describe('getBrowserLanguage', () => {
  test('normalizes first-run browser tags including script plus region Chinese', () => {
    const original = globalThis.navigator
    try {
      const cases: [string[], string][] = [
        [
          ['zh-Hant-TW'],
          'zh_TW',
        ],
        [
          ['zh-Hant-HK'],
          'zh_TW',
        ],
        [
          ['zh-Hans-CN'],
          'zh_CN',
        ],
        [
          ['fr-FR'],
          'fr_FR',
        ],
        [
          ['xx-YY', 'en-US'],
          'en',
        ],
      ]
      for (const [languages, expected] of cases) {
        Object.defineProperty(globalThis, 'navigator', {
          value: { language: languages[0], languages },
          configurable: true,
        })
        expect(getBrowserLanguage()).toBe(expected)
      }
    }
    finally {
      Object.defineProperty(globalThis, 'navigator', {
        value: original,
        configurable: true,
      })
    }
  })
})
