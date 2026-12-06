import type { TwoFAStatus } from '@/api/2fa'

export interface MFANudgeInput {
  status: Pick<TwoFAStatus, 'enabled' | 'policy_source'>
  userId?: number
  isDemo: boolean
  dismissed: boolean
}

/**
 * Whether to remind the signed-in account that it has no second factor.
 *
 * Hidden until /2fa_status has answered (policy_source is unset before), when
 * a factor is enrolled, when a policy already forces enrolment, on the demo
 * where enrolment is refused, and once this user dismissed it in this browser.
 */
export function shouldShowMFANudge({ status, userId, isDemo, dismissed }: MFANudgeInput): boolean {
  if (!userId || isDemo || dismissed)
    return false
  return status.policy_source === 'optional' && !status.enabled
}

export function mfaNudgeStorageKey(userId: number): string {
  return `nginx-ui:mfa-nudge-dismissed:${userId}`
}

type NudgeStorage = Pick<Storage, 'getItem' | 'setItem'>

// Browser storage can be missing or throw (private windows, blocked site
// data). The banner then simply shows again, which is the safe direction.
export function readMFANudgeDismissed(storage: NudgeStorage | undefined, userId?: number): boolean {
  if (!storage || !userId)
    return false
  try {
    return storage.getItem(mfaNudgeStorageKey(userId)) === '1'
  }
  catch {
    return false
  }
}

export function writeMFANudgeDismissed(storage: NudgeStorage | undefined, userId?: number): void {
  if (!storage || !userId)
    return
  try {
    storage.setItem(mfaNudgeStorageKey(userId), '1')
  }
  catch {
    // Dismissal lasts for this page only.
  }
}
