import type { NginxControlOperation } from '../src/api/ngx'
import { describe, expect, test } from 'bun:test'

Object.assign(globalThis, {
  $gettext: (message: string) => message,
})
const { registerError } = await import('../src/lib/http/error')
const { getRestartFailureMessage } = await import('../src/components/NginxControl/restartRecovery')

const failed: NginxControlOperation = {
  id: '5f0b3a55-3b3d-4a3b-9b6b-5a4c4f0a3a10',
  action: 'restart',
  state: 'failed',
  started_at: '2026-12-31T00:00:00Z',
  level: 4,
}

describe('message of a failed Nginx restart', () => {
  test('an error code is translated', async () => {
    registerError('nginx', {
      50004: () => 'translated',
    })

    expect(await getRestartFailureMessage({
      ...failed,
      message: 'English text',
      error: { scope: 'nginx', code: 50004, message: 'English text' },
    })).toBe('translated')
  })

  test('command output is shown as it is', async () => {
    expect(await getRestartFailureMessage({ ...failed, message: 'nginx: [emerg] boom' })).toBe('nginx: [emerg] boom')
    expect(await getRestartFailureMessage(failed)).toBeUndefined()
  })
})
