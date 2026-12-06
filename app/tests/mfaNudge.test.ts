import { describe, expect, test } from 'bun:test'
import {
  mfaNudgeStorageKey,
  readMFANudgeDismissed,
  shouldShowMFANudge,
  writeMFANudgeDismissed,
} from '../src/lib/auth/mfaNudge'

function memoryStorage() {
  const values = new Map<string, string>()
  return {
    values,
    getItem: (key: string) => values.get(key) ?? null,
    setItem: (key: string, value: string) => { values.set(key, value) },
  }
}

const noFactor = { enabled: false, policy_source: 'optional' as const }

describe('shouldShowMFANudge', () => {
  test('shows for an account without a second factor while no policy forces one', () => {
    expect(shouldShowMFANudge({
      status: noFactor,
      userId: 1,
      isDemo: false,
      dismissed: false,
    })).toBe(true)
  })

  test('hides once a factor is enrolled', () => {
    expect(shouldShowMFANudge({
      status: { enabled: true, policy_source: 'optional' },
      userId: 1,
      isDemo: false,
      dismissed: false,
    })).toBe(false)
  })

  test('hides when the global or a per-user policy already forces enrolment', () => {
    for (const policy_source of ['global', 'user'] as const) {
      expect(shouldShowMFANudge({
        status: { enabled: false, policy_source },
        userId: 1,
        isDemo: false,
        dismissed: false,
      })).toBe(false)
    }
  })

  test('hides before the status has loaded', () => {
    expect(shouldShowMFANudge({
      status: { enabled: false },
      userId: 1,
      isDemo: false,
      dismissed: false,
    })).toBe(false)
  })

  test('hides without a known user, on the demo, and after dismissal', () => {
    expect(shouldShowMFANudge({
      status: noFactor,
      userId: undefined,
      isDemo: false,
      dismissed: false,
    })).toBe(false)
    expect(shouldShowMFANudge({
      status: noFactor,
      userId: 1,
      isDemo: true,
      dismissed: false,
    })).toBe(false)
    expect(shouldShowMFANudge({
      status: noFactor,
      userId: 1,
      isDemo: false,
      dismissed: true,
    })).toBe(false)
  })
})

describe('MFA nudge dismissal', () => {
  test('is remembered per user', () => {
    const storage = memoryStorage()
    expect(readMFANudgeDismissed(storage, 1)).toBe(false)
    writeMFANudgeDismissed(storage, 1)
    expect(readMFANudgeDismissed(storage, 1)).toBe(true)
    expect(readMFANudgeDismissed(storage, 2)).toBe(false)
    expect(storage.values.get(mfaNudgeStorageKey(1))).toBe('1')
  })

  test('falls back to showing the banner when storage is unavailable', () => {
    const throwing = {
      getItem: () => { throw new Error('blocked') },
      setItem: () => { throw new Error('blocked') },
    }
    expect(() => writeMFANudgeDismissed(throwing, 1)).not.toThrow()
    expect(readMFANudgeDismissed(throwing, 1)).toBe(false)
    expect(readMFANudgeDismissed(undefined, 1)).toBe(false)
    expect(readMFANudgeDismissed(memoryStorage(), undefined)).toBe(false)
  })
})
