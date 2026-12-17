import { describe, expect, test } from 'bun:test'

// Stand in for vue3-gettext: translate a known msgid, keep the English otherwise.
const translations: Record<string, string> = {
  'Deploy target': '部署目标',
}

function fakeGettext(text: string): string {
  return translations[text] ?? text
}

Object.assign(globalThis, { $gettext: fakeGettext })

const { translatePluginText } = await import('../src/plugin/text')

describe('translatePluginText', () => {
  test('translates a text the plugin registered', () => {
    expect(translatePluginText('Deploy target')).toBe('部署目标')
  })

  test('keeps the English msgid when nothing translates it', () => {
    expect(translatePluginText('Webhook URL')).toBe('Webhook URL')
  })

  test('returns an empty string for absent or empty text', () => {
    expect(translatePluginText(undefined)).toBe('')
    expect(translatePluginText('')).toBe('')
  })
})
