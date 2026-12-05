import type { SettingsField } from '@/api/plugin'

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
