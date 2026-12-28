import { readFileSync } from 'node:fs'
import { describe, expect, test } from 'bun:test'

Object.assign(globalThis, {
  $gettext: (message: string) => message,
})

const { buildSettingCatalog } = await import('../src/views/preference/catalog')

const source = readFileSync(new URL('../src/views/preference/tabs/CertSettings.vue', import.meta.url), 'utf8')
const rows = source.split('<SettingRow').slice(1)

describe('certificate settings', () => {
  test('the page and the search show the same rows with the same words', () => {
    const entries = buildSettingCatalog().filter(entry => entry.section === 'cert')
    const shown = rows.map(row => ({
      path: row.match(/path="([^"]+)"/)?.[1],
      title: row.match(/:title="\$gettext\('([^']+)'\)"/)?.[1],
      description: row.match(/:description="\$gettext\('([^']+)'\)"/)?.[1],
    }))
    const byPath = (a: { path?: string }, b: { path?: string }) => String(a.path).localeCompare(String(b.path))
    expect(shown.sort(byPath)).toEqual(entries
      .map(({ path, title, description }) => ({ path, title, description }))
      .sort(byPath))
  })

  test('renewal after issuance can be turned off and is limited to a year', () => {
    const row = rows.find(row => row.includes('path="cert.renew_after_issuance_days"'))
    expect(row).toContain('v-model:value="data.cert.renew_after_issuance_days"')
    expect(row).toContain(':min="0"')
    expect(row).toContain(':max="365"')
  })

  test('clearing the days turns renewal after issuance off', () => {
    const store = readFileSync(new URL('../src/views/preference/store/index.ts', import.meta.url), 'utf8')
    const body = store.match(/function normalizeBeforeSave\(\) \{([\s\S]*?)\n {2}\}/)?.[1] ?? ''
    // The store needs the whole app, so only this function is run.
    // eslint-disable-next-line no-new-func
    const normalize = new Function('data', body)
    for (const [value, saved] of [
      [null, 0],
      [0, 0],
      [15, 15],
    ]) {
      const data = {
        value: {
          cert: { http_challenge_port: '9180', renew_after_issuance_days: value },
        },
      }
      normalize(data)
      expect(data.value.cert.renew_after_issuance_days).toBe(saved)
    }
  })
})
