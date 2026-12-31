import { AxiosHeaders } from 'axios'
import { describe, expect, test } from 'bun:test'
import { isReadOnlyUserRefusal, normalizeHttpError, shouldLogoutOnAuthFailure } from '../src/lib/http/normalizeError'

Object.assign(globalThis, {
  $gettext: (message: string) => message,
})
const { registerError, summarizeRequestError, translateError } = await import('../src/lib/http/error')

describe('a directive refused for its path', () => {
  test('the message names the directive and the path or the file', async () => {
    const { default: configErrors } = await import('../src/constants/errors/config')
    registerError('config', configErrors)

    expect(await translateError({
      scope: 'config',
      code: 40031,
      message: 'untranslated',
      params: ['access_log', '/etc/nginx/logs/a.log'],
    })).toBe('The log path of access_log is in a protected location or cannot be checked: /etc/nginx/logs/a.log. Use an absolute path in the Nginx log directory, usually /var/log/nginx/')
    expect(await translateError({
      scope: 'config',
      code: 40036,
      message: 'untranslated',
      params: ['/etc/nginx/conf.d/a.conf', 'error_log'],
    })).toBe('The log path of error_log in the included file /etc/nginx/conf.d/a.conf is not allowed. Use an absolute path in the Nginx log directory, usually /var/log/nginx/')
  })
})

describe('HTTP error normalization', () => {
  test('only current-session 403 responses log out, not old requests or 5xx failures', () => {
    const config = {
      headers: new AxiosHeaders({ Authorization: 'current-token' }),
    }
    expect(shouldLogoutOnAuthFailure({
      config,
      response: { status: 403 },
    }, 'current-token')).toBe(true)
    expect(shouldLogoutOnAuthFailure({
      config,
      response: { status: 403 },
    }, 'new-token')).toBe(false)
    expect(shouldLogoutOnAuthFailure({
      config,
      response: { status: 503 },
    }, 'current-token')).toBe(false)
    expect(shouldLogoutOnAuthFailure({
      response: { status: 403 },
    }, 'current-token')).toBe(false)
    expect(shouldLogoutOnAuthFailure({
      config: { ...config, skipAuthRedirect: true },
      response: { status: 403 },
    }, 'current-token')).toBe(false)
  })
  test('a refused request keeps the session, a failed authentication ends it', () => {
    const config = {
      headers: new AxiosHeaders({ Authorization: 'current-token' }),
    }
    const readOnly = {
      config,
      response: {
        status: 403,
        data: { scope: 'middleware', code: 40305, message: 'your account is read-only' },
      },
    }
    expect(shouldLogoutOnAuthFailure(readOnly, 'current-token')).toBe(false)
    expect(isReadOnlyUserRefusal(readOnly)).toBe(true)

    const secretFile = {
      config,
      response: {
        status: 403,
        data: { scope: 'config', code: 40019 },
      },
    }
    expect(shouldLogoutOnAuthFailure(secretFile, 'current-token')).toBe(false)
    expect(isReadOnlyUserRefusal(secretFile)).toBe(false)

    const signedOut = {
      config,
      response: {
        status: 403,
        data: { message: 'Authorization failed' },
      },
    }
    expect(shouldLogoutOnAuthFailure(signedOut, 'current-token')).toBe(true)
    expect(isReadOnlyUserRefusal(signedOut)).toBe(false)
  })
  test('HTML errors show the status instead of the response body', async () => {
    const error = normalizeHttpError({
      response: { status: 503, data: '<html>private proxy details</html>' },
    })
    expect(await translateError(error)).toBe('Server error (HTTP 503)')
    expect(JSON.stringify(error)).not.toContain('private proxy details')
  })

  test('empty and malformed response bodies retain their status', async () => {
    for (const data of [
      null,
      '',
      false,
      [],
      { error: 'failure' },
      { message: 123 },
    ]) {
      const error = normalizeHttpError({
        response: { status: 502, data },
      })
      expect(await translateError(error)).toBe('Server error (HTTP 502)')
    }
  })

  test('preserves structured error codes, parameters and translation', async () => {
    registerError('test-scope', {
      12: () => 'Failure for {0}',
    })
    const error = normalizeHttpError({
      response: {
        status: 500,
        data: {
          scope: 'test-scope',
          code: 12,
          message: 'fallback',
          params: ['config'],
        },
      },
    })
    expect(error.code).toBe(12)
    expect(error.httpStatus).toBe(500)
    expect(await translateError(error)).toBe('Failure for config')
  })

  test('preserves numeric login codes, validation details and numeric parameters', async () => {
    const validation = { name: 'required' }
    const error = normalizeHttpError({
      response: {
        status: 500,
        data: {
          code: 4043,
          errors: validation,
          params: [123],
        },
      },
    })
    expect(error.code).toBe(4043)
    expect(error).toMatchObject({
      errors: validation,
      params: ['123'],
    })
  })

  test('preserves explicit messages and deliberate empty messages', async () => {
    for (const message of ['Database unavailable', '']) {
      const error = normalizeHttpError({
        response: {
          status: 500,
          data: { message },
        },
      })
      expect(await translateError(error)).toBe(message)
    }
  })

  test('logs only status, code and message, never the credential headers or body', () => {
    const summary = summarizeRequestError({
      code: 'ERR_BAD_RESPONSE',
      message: 'Authorization failed',
      config: {
        headers: {
          Authorization: 'Bearer log-secret-token',
        },
      },
      request: {
        headers: { Authorization: 'Bearer log-secret-token' },
      },
      response: {
        status: 403,
        data: { password: 'response-body-secret' },
      },
    })

    expect(summary).toEqual({
      status: 403,
      code: 'ERR_BAD_RESPONSE',
      message: 'Authorization failed',
    })
    expect(JSON.stringify(summary)).not.toContain('log-secret')
    expect(JSON.stringify(summary)).not.toContain('response-body-secret')
  })

  test('preserves transport errors and discards untrusted metadata', async () => {
    const error = normalizeHttpError({
      code: 'ERR_NETWORK',
      message: 'Network Error',
      config: {
        headers: { Authorization: 'secret' },
      },
    })
    expect(await translateError(error)).toBe('Network Error')
    expect(JSON.stringify(error)).not.toContain('secret')
    expect(normalizeHttpError(null).message).toBe('Network error')
  })
})
