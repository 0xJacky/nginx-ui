import { beforeEach, describe, expect, mock, test } from 'bun:test'
import { ref } from 'vue'
import { applyCurdTranslations, registerCurdTranslationsHost } from '../src/language/curdLocale'

const setLocaleMessage = mock((_locale: string, _messages: Record<string, unknown>) => {})
// Mirrors the composer ref the implementation activates after every write.
const locale = ref('')

function registerFakeComposer() {
  const symbol = Symbol('vue-i18n')
  registerCurdTranslationsHost({
    __VUE_I18N_SYMBOL__: symbol,
    _context: {
      provides: {
        [symbol]: {
          global: { setLocaleMessage, locale },
        },
      },
    },
  })
}

function messagesFor(locale: string): Record<string, unknown> {
  // Later calls replace an earlier bundle for the same locale.
  const call = setLocaleMessage.mock.calls.findLast(([value]) => value === locale)
  expect(call).toBeDefined()
  return call![1]
}

beforeEach(() => {
  setLocaleMessage.mockClear()
  registerFakeComposer()
})

describe('curd locale wiring', () => {
  test('uses curd BCP-47 casing and translates its token keys through the host catalog', () => {
    applyCurdTranslations('zh_CN', {
      'Total': '总计',
      'Add': '添加',
      'Please fill all fields correctly': '请正确填写所有字段',
      'This field should not be empty': '该字段不能为空',
    })

    const zh = messagesFor('zh-CN')
    expect(zh.total).toBe('总计')
    expect(zh.add).toBe('添加')
    expect(zh.formValidateError).toBe('请正确填写所有字段')
    expect((zh.validate as Record<string, unknown>).required).toBe('该字段不能为空')
    // The fallback write happens first; the native locale stays active.
    expect(locale.value).toBe('zh-CN')
  })

  test('maps non-Chinese host languages to the en-US slot curd selects', () => {
    applyCurdTranslations('fr_FR', {
      'Total': 'Total',
      'Add': 'Ajouter',
      'Please fill all fields correctly': 'Veuillez remplir tous les champs correctement',
    })

    const french = messagesFor('en-US')
    expect(french.add).toBe('Ajouter')
    expect(french.formValidateError).toBe('Veuillez remplir tous les champs correctement')
    expect(locale.value).toBe('en-US')
  })

  test('keeps English defaults for en and restores the fallback for Chinese', () => {
    applyCurdTranslations('fr_FR', { Add: 'Ajouter' })
    expect(messagesFor('en-US').add).toBe('Ajouter')

    applyCurdTranslations('en')
    expect(messagesFor('en-US').add).toBe('Add')
    expect(locale.value).toBe('en-US')

    applyCurdTranslations('fr_FR', { Add: 'Ajouter' })
    applyCurdTranslations('zh_TW', { Add: '新增' })
    expect(messagesFor('zh-TW').add).toBe('新增')
    // Reset the fallback so a Chinese UI never mixes in a stale French copy.
    expect(messagesFor('en-US').add).toBe('Add')
    // The reset was written before zh-TW, so the native locale stays active.
    expect(locale.value).toBe('zh-TW')
  })

  test('falls back to English msgids when a catalog entry is empty', () => {
    applyCurdTranslations('es', { Add: '' })
    expect(messagesFor('en-US').add).toBe('Add')
  })

  test('keeps curd native Chinese copy for keys the host catalog does not translate', () => {
    applyCurdTranslations('zh_CN', { Add: '主机添加' })

    const zh = messagesFor('zh-CN')
    // This synthetic partial catalog carries no safety_text msgid, so it
    // exercises the fallback path where curd's native bundle wins over the
    // English msgid. The host catalogs themselves do translate that msgid.
    expect((zh.validate as Record<string, unknown>).safety_text)
      .toBe('此字段应该只包含字母、Unicode字符、数字和-_./:')
    // Keys the host catalog translates still overlay the native copy.
    expect(zh.add).toBe('主机添加')
  })

  test('keeps curd native Traditional Chinese copy as the fallback', () => {
    applyCurdTranslations('zh_TW', {})

    const zhTw = messagesFor('zh-TW')
    expect((zhTw.validate as Record<string, unknown>).safety_text)
      .toBe('此欄位應該只包含字母、Unicode字元、數字和-_./:')
    expect(zhTw.add).toBe('新增')
  })
})
