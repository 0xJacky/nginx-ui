import { afterEach, beforeEach, describe, expect, jest, mock, test } from 'bun:test'

const messageError = mock(() => {})
const notificationError = mock(() => {})

// Mock the static antdv-next message and notification singletons that
// @uozi-admin/curd also imports, before the error module resolves them.
mock.module('antdv-next', () => ({
  message: {
    error: messageError,
  },
  notification: {
    error: notificationError,
  },
}))

Object.assign(globalThis, {
  $gettext: (value: string) => value,
})

const { useMessageDedupe } = await import('../src/lib/http/error')

describe('HTTP error message holder', () => {
  beforeEach(() => {
    messageError.mockClear()
    notificationError.mockClear()
  })

  afterEach(() => {
    jest.useRealTimers()
  })

  test('reports short API errors through the static antdv-next message holder', async () => {
    await useMessageDedupe().error('deploy target config field zone_id is invalid')
    expect(messageError).toHaveBeenCalledTimes(1)
    expect(messageError).toHaveBeenCalledWith('deploy target config field zone_id is invalid', 5)
    expect(notificationError).not.toHaveBeenCalled()
  })

  test('routes long errors to a closable, persistent notification', async () => {
    const content = `${'deploy target config field zone_id is invalid: '.repeat(3)}check the DNS provider permissions`
    expect(content.length).toBeGreaterThan(80)

    await useMessageDedupe().error(content)

    expect(messageError).not.toHaveBeenCalled()
    expect(notificationError).toHaveBeenCalledTimes(1)
    expect(notificationError).toHaveBeenCalledWith({
      key: content,
      title: 'Server error',
      description: content,
      placement: 'bottomRight',
      duration: false,
      closable: true,
      style: { width: '360px' },
    })
  })

  test('reuses one persistent notification for refreshes beyond the dedupe window', async () => {
    jest.useFakeTimers()
    const dedupe = useMessageDedupe()
    const content = `${'deploy target config field zone_id is invalid: '.repeat(3)}check the DNS provider permissions`
    expect(content.length).toBeGreaterThan(80)

    // A page that reloads itself reports the same failure every 8 seconds,
    // which is outside the 5 second dedupe window, as on the Nodes page.
    for (let index = 0; index < 5; index++) {
      if (index > 0)
        jest.advanceTimersByTime(8000)
      await dedupe.error(content)
    }

    expect(messageError).not.toHaveBeenCalled()
    expect(notificationError).toHaveBeenCalledTimes(5)
    for (const call of notificationError.mock.calls) {
      expect((call[0] as { key?: string }).key).toBe(content)
    }
  })

  test('suppresses the same content within the dedupe interval', async () => {
    const dedupe = useMessageDedupe(60_000)
    const content = 'deploy target config field zone_id is invalid'
    await dedupe.error(content)
    await dedupe.error(content)
    expect(messageError).toHaveBeenCalledTimes(1)
  })

  test('also deduplicates long notification content', async () => {
    const dedupe = useMessageDedupe(60_000)
    const content = `deploy target config field zone_id is invalid ${'and still unavailable '.repeat(3)}`
    await dedupe.error(content)
    await dedupe.error(content)
    expect(notificationError).toHaveBeenCalledTimes(1)
  })
})
