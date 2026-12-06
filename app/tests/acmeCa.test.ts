import { describe, expect, test } from 'bun:test'
import { CA_SERVER_OPTIONS } from '../src/constants/acme'
import {
  caDirectoryHost,
  effectiveCaDirectory,
  isLetsEncryptDirectory,
  LETS_ENCRYPT_DIRECTORY,
} from '../src/utils/acmeCa'

describe('ACME certificate authority', () => {
  test('Let\'s Encrypt is recognized by the host of its directory', () => {
    expect(isLetsEncryptDirectory('https://acme-v02.api.letsencrypt.org/directory')).toBe(true)
    expect(isLetsEncryptDirectory('https://acme-staging-v02.api.letsencrypt.org/directory')).toBe(true)
    expect(isLetsEncryptDirectory(' HTTPS://ACME-V02.API.LETSENCRYPT.ORG./directory ')).toBe(true)
    expect(isLetsEncryptDirectory('https://acme.zerossl.com/v2/DV90')).toBe(false)
    expect(isLetsEncryptDirectory('https://letsencrypt.org.example.com/directory')).toBe(false)
    expect(isLetsEncryptDirectory('not a url')).toBe(false)
    expect(caDirectoryHost('')).toBe('')
  })

  test('the ACME user directory wins, then the settings, then Let\'s Encrypt', () => {
    expect(effectiveCaDirectory('https://acme.zerossl.com/v2/DV90', undefined)).toBe('https://acme.zerossl.com/v2/DV90')
    expect(effectiveCaDirectory('', 'https://dv.acme-v02.api.pki.goog/directory')).toBe('https://dv.acme-v02.api.pki.goog/directory')
    expect(effectiveCaDirectory('', '')).toBe(LETS_ENCRYPT_DIRECTORY)
  })

  test('the directory stays unknown while a value it depends on loads', () => {
    expect(effectiveCaDirectory(undefined, '')).toBeUndefined()
    expect(effectiveCaDirectory('', undefined)).toBeUndefined()
  })

  test('the discontinued Buypass directories are no longer suggested', () => {
    expect(CA_SERVER_OPTIONS.some(option => option.value.includes('buypass'))).toBe(false)
  })
})
