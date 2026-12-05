import { describe, expect, test } from 'bun:test'

Object.assign(globalThis, {
  $gettext: (text: string) => text,
})

const { boundSecretRefusal } = await import('../src/views/system/plugins/settingsForm')

describe('boundSecretRefusal', () => {
  test('reads the secret and the changed setting of a 55034 error', () => {
    expect(boundSecretRefusal({
      scope: 'plugin',
      code: 55034,
      message: 'enter {0} again to use it with a changed {1}',
      params: ['api_key', 'url'],
    })).toEqual({ secret: 'api_key', field: 'url' })
  })

  test('accepts the code as a string', () => {
    expect(boundSecretRefusal({
      scope: 'plugin',
      code: '55034',
      params: ['api_key', 'url'],
    }))
      .toEqual({ secret: 'api_key', field: 'url' })
  })

  test('ignores every other error', () => {
    expect(boundSecretRefusal(undefined)).toBeNull()
    expect(boundSecretRefusal('enter api_key again')).toBeNull()
    expect(boundSecretRefusal({
      scope: 'plugin',
      code: 55018,
      params: ['api_key'],
    })).toBeNull()
    expect(boundSecretRefusal({
      scope: 'user',
      code: 55034,
      params: ['api_key', 'url'],
    })).toBeNull()
    expect(boundSecretRefusal({ scope: 'plugin', code: 55034 })).toBeNull()
    expect(boundSecretRefusal({
      scope: 'plugin',
      code: 55034,
      params: ['api_key'],
    })).toBeNull()
    expect(boundSecretRefusal({
      scope: 'plugin',
      code: 55034,
      params: ['', 'url'],
    })).toBeNull()
  })
})
