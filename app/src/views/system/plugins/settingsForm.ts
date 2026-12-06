import type { SettingsField } from '@/api/plugin'
import { isAxiosError } from 'axios'
import { isTwoFactorCancelled, resolveErrorMessage } from '@/lib/http'
import { normalizeHttpError } from '@/lib/http/normalizeError'

/** Empty values compare equal whatever their shape, so an untouched field stays clean. */
function comparable(value: unknown): string {
  if (value === undefined || value === null || value === '')
    return ''
  if (Array.isArray(value) && value.length === 0)
    return ''
  return JSON.stringify(value)
}

/** Keys of the fields whose value differs from the saved one. */
export function changedSettingKeys(
  fields: SettingsField[],
  values: Record<string, unknown>,
  saved: Record<string, unknown>,
): string[] {
  return fields
    .filter(field => comparable(values[field.key]) !== comparable(saved[field.key]))
    .map(field => field.key)
}

/** A deep copy that keeps the form and the saved snapshot apart. */
export function cloneSettings(values: Record<string, unknown>): Record<string, unknown> {
  return JSON.parse(JSON.stringify(values ?? {})) as Record<string, unknown>
}

/** Text a plugin supplied, translated when the plugin registered a translation for it. */
export function translatePluginText(text: string | undefined): string {
  return text
    ? $gettext(text)
    : ''
}

/**
 * The error code a save or a test answers with when it would keep a stored
 * secret while a setting the secret is bound to changed.
 */
const boundSecretErrorCode = 55034

/** A save or a test refused until the person enters a secret again. */
export interface BoundSecretRefusal {
  /** Key of the secret to enter again. */
  secret: string
  /** Key of the changed setting the secret is bound to. */
  field: string
}

/** Reads such a refusal out of a failed request, so the form can mark the secret. */
export function boundSecretRefusal(error: unknown): BoundSecretRefusal | null {
  if (!error || typeof error !== 'object')
    return null
  const { scope, code, params } = error as { scope?: unknown, code?: unknown, params?: unknown }
  if (scope !== 'plugin' || Number(code) !== boundSecretErrorCode || !Array.isArray(params))
    return null
  const [secret, field] = params as unknown[]
  return typeof secret === 'string' && secret && typeof field === 'string' && field
    ? { secret, field }
    : null
}

/** What a failed save or test tells the person. */
export interface SettingsFailure {
  /** The text to show. Empty when the person dismissed the second factor prompt. */
  message: string
  /** Set when the failure asks the person to enter a secret again. */
  refusal?: BoundSecretRefusal
}

/**
 * Reads a save or a test sent with skipErrHandling. The panel shows the
 * failure itself, so the global error toast stays quiet and it appears once.
 */
export async function settingsFailure(error: unknown, fallback: string): Promise<SettingsFailure> {
  if (isTwoFactorCancelled(error))
    return { message: '' }
  // A rejection the interceptor already built, such as a dismissed second
  // factor prompt, is read as it is.
  const failure = isAxiosError(error)
    ? normalizeHttpError(error)
    : error
  const message = await resolveErrorMessage(failure, fallback)
  const refusal = boundSecretRefusal(failure)
  return refusal
    ? { message, refusal }
    : { message }
}

/** What save rejects with for a custom settings panel. */
export interface SettingsSaveError extends Error {
  /** Key of the secret to enter again, when a setting it is bound to changed. */
  field?: string
}

/**
 * Turns a failed save into the error a custom settings panel receives.
 * `secret` names the secret to enter again, if any.
 */
export function settingsSaveError(message: string, fallback: string, secret?: string): SettingsSaveError {
  const error: SettingsSaveError = new Error(message || fallback)
  if (secret)
    error.field = secret
  return error
}
