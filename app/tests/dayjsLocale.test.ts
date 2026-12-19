import { afterEach, describe, expect, test } from 'bun:test'
import dayjs from 'dayjs'
import { loadDayjsLocale, resolveDayjsLocale } from '../src/lib/helper/dayjsLocale'

afterEach(() => {
  dayjs.locale('en')
})

describe('resolveDayjsLocale', () => {
  test('maps every catalog code through its direct or base dayjs name', () => {
    expect(resolveDayjsLocale('fr_FR')).toBe('fr')
    expect(resolveDayjsLocale('de_DE')).toBe('de')
    expect(resolveDayjsLocale('ja_JP')).toBe('ja')
    expect(resolveDayjsLocale('ko_KR')).toBe('ko')
    expect(resolveDayjsLocale('pt_PT')).toBe('pt')
    expect(resolveDayjsLocale('ru_RU')).toBe('ru')
    expect(resolveDayjsLocale('tr_TR')).toBe('tr')
    expect(resolveDayjsLocale('uk_UA')).toBe('uk')
    expect(resolveDayjsLocale('zh_CN')).toBe('zh-cn')
    expect(resolveDayjsLocale('zh_TW')).toBe('zh-tw')
    expect(resolveDayjsLocale('es')).toBe('es')
    expect(resolveDayjsLocale('it_IT')).toBe('it')
    expect(resolveDayjsLocale('ar')).toBe('ar')
    expect(resolveDayjsLocale('vi_VN')).toBe('vi')
    expect(resolveDayjsLocale('sv_SE')).toBe('sv')
    expect(resolveDayjsLocale('en')).toBeUndefined()
    expect(resolveDayjsLocale('xx-YY')).toBeUndefined()
  })
})

describe('loadDayjsLocale', () => {
  test('loads the locale for region-qualified catalog codes', async () => {
    await loadDayjsLocale('fr_FR')
    expect(dayjs.locale()).toBe('fr')

    await loadDayjsLocale('ja_JP')
    expect(dayjs.locale()).toBe('ja')

    await loadDayjsLocale('pt_PT')
    expect(dayjs.locale()).toBe('pt')

    await loadDayjsLocale('zh_CN')
    expect(dayjs.locale()).toBe('zh-cn')

    await loadDayjsLocale('zh_TW')
    expect(dayjs.locale()).toBe('zh-tw')

    await loadDayjsLocale('sv_SE')
    expect(dayjs.locale()).toBe('sv')
  })

  test('falls back to English for an unknown language', async () => {
    await loadDayjsLocale('fr_FR')
    await loadDayjsLocale('xx-YY')
    expect(dayjs.locale()).toBe('en')
  })
})
