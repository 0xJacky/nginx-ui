import { AxiosError } from 'axios'
import { describe, expect, test } from 'bun:test'

Object.assign(globalThis, {
  $gettext: (text: string) => text,
})

const { boundSecretRefusal, settingsFailure, settingsSaveError } = await import('../src/views/system/plugins/settingsForm')

/** A failed request as axios rejects it when the global error handling is skipped. */
function failedRequest(status: number, data: unknown): AxiosError {
  return new AxiosError('Request failed', 'ERR_BAD_RESPONSE', undefined, undefined, {
    status,
    statusText: '',
    headers: {},
    config: {} as never,
    data,
  })
}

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

describe('settingsFailure', () => {
  test('translates a refused save and keeps the refusal of a raw axios error', async () => {
    const failure = await settingsFailure(failedRequest(500, {
      scope: 'plugin',
      code: 55034,
      message: 'enter {0} again to use it with a changed {1}',
      params: ['api_key', 'url'],
    }), 'Failed to save the plugin settings')
    expect(failure).toEqual({
      message: 'Enter api_key again to use it with a changed url',
      refusal: { secret: 'api_key', field: 'url' },
    })
  })

  test('reads any other server error without a refusal', async () => {
    expect(await settingsFailure(failedRequest(500, {
      scope: 'plugin',
      code: 55018,
      message: 'plugin setting {0} is invalid',
      params: ['url'],
    }), 'Failed to save the plugin settings')).toEqual({
      message: 'Plugin setting url is invalid',
    })
  })

  test('never shows an HTML error page', async () => {
    const failure = await settingsFailure(failedRequest(502, '<html>proxy details</html>'), 'Failed to save the plugin settings')
    expect(failure).toEqual({ message: 'Server error (HTTP 502)' })
  })

  test('shows nothing for a dismissed second factor prompt', async () => {
    expect(await settingsFailure({
      scope: 'auth',
      code: 'two_factor_cancelled',
      message: '',
    }, 'Failed to save the plugin settings')).toEqual({ message: '' })
  })

  test('falls back for an error without a message', async () => {
    expect(await settingsFailure(undefined, 'Failed to test the plugin settings'))
      .toEqual({ message: 'Failed to test the plugin settings' })
  })
})

describe('settingsSaveError', () => {
  test('is an Error that names the secret to enter again', () => {
    const error = settingsSaveError('Enter API key again', 'Failed to save the plugin settings', 'api_key')
    expect(error).toBeInstanceOf(Error)
    expect(error.message).toBe('Enter API key again')
    expect(error.field).toBe('api_key')
  })

  test('uses the fallback text when nothing is shown and names no field otherwise', () => {
    const error = settingsSaveError('', 'Failed to save the plugin settings')
    expect(error.message).toBe('Failed to save the plugin settings')
    expect('field' in error).toBe(false)
  })
})
