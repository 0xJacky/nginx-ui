import type { ConfigurationField, ConfigurationFieldType } from '@/api/plugin'
import { PROTECTED_VALUE_PLACEHOLDER } from '@/api/settings'

/** The form control that edits one field. A secret reads as a masked input, a list as row inputs. */
export type ConfigurationFieldControl = ConfigurationFieldType | 'secret'

/** A stored value reads back as the redaction placeholder instead of its plaintext. */
export function isConfigurationValueRedacted(value?: string): boolean {
  return value === PROTECTED_VALUE_PLACEHOLDER
}

/**
 * Picks the control for a field. Any redacted value renders as the masked
 * secret input whatever its declared type: the placeholder must not reach a
 * typed control, which cannot parse it and would replace the stored value
 * from an unrelated edit. A latched field keeps the masked control while the
 * user edits it, so the first keystroke cannot swap the control and drop the
 * focus that later keystrokes need. A list field uses the list control only
 * for a value the list control understands; any other value falls back to the
 * field's text or secret control, which preserves it verbatim.
 */
export function configurationFieldControl(
  field: Pick<ConfigurationField, 'type' | 'secret'>,
  value?: string,
  secretLocked = false,
): ConfigurationFieldControl {
  if (secretLocked || isConfigurationValueRedacted(value))
    return 'secret'
  if (field.type === 'bool')
    return 'bool'
  if (field.type === 'number')
    return 'number'
  if (field.type === 'textarea')
    return 'textarea'
  if (field.type === 'list') {
    if (isConfigurationListValue(value))
      return 'list'
    return field.secret
      ? 'secret'
      : 'text'
  }
  if (field.secret)
    return 'secret'
  return 'text'
}

/**
 * Whether a field stays latched to the masked control after its value stopped
 * being redacted. The latch starts at a redacted value and survives the user
 * replacing it or explicitly clearing it to an empty string, because the
 * control must not change under the user's hands. Only a model reset
 * (undefined, as when a form reset or a kind change drops the key) releases
 * it, and a value that was never redacted never latches.
 */
export function configurationSecretControlLocked(locked: boolean, value?: string): boolean {
  if (value === undefined)
    return false
  if (isConfigurationValueRedacted(value))
    return true
  return locked
}

/**
 * Derives the latched masked-control map from the live model. Every field that
 * stays latched after the transition keeps an entry, and every other field is
 * omitted: a redacted value latches a field, a latched field stays latched
 * through a replacement or an explicit clear, a model reset (undefined, as
 * when a form reset or a kind change drops the key) releases it, and a value
 * that was never redacted never latches.
 *
 * A list field is the exception to the explicit clear: a stored list reads
 * back as the redaction placeholder and latches the masked input, which
 * cannot edit rows. Clearing it to an empty string is the only way back to
 * the list editor, so that field alone is unlatched; every other latched
 * field, list or not, stays masked. Without the field declaration the caller
 * gets the type-agnostic latch above.
 */
export function configurationSecretControlLocks(
  previous: Record<string, boolean>,
  values: Record<string, string | undefined>,
  fields?: Pick<ConfigurationField, 'key' | 'type'>[],
): Record<string, boolean> {
  const listKeys = new Set((fields ?? [])
    .filter(field => field.type === 'list')
    .map(field => field.key))
  const locks: Record<string, boolean> = {}
  for (const [key, value] of Object.entries(values)) {
    if (listKeys.has(key) && value === '')
      continue
    if (configurationSecretControlLocked(previous[key] ?? false, value))
      locks[key] = true
  }
  return locks
}

/**
 * Whether a masked secret control reads as a multi-line input. A textarea
 * field keeps the line breaks of a pasted value such as a PEM key, which a
 * single-line input would drop and save as a broken key.
 */
export function configurationSecretMultiline(field: Pick<ConfigurationField, 'type'>): boolean {
  return field.type === 'textarea'
}

/** The fixed mask a stored secret shows while hidden. It is rendered as an overlay and never as the input value. */
export const CONFIGURATION_SECRET_MASK = '••••••••'

/**
 * A redacted value displays as an empty input; the overlay supplies the mask,
 * so the mask and any text appended to it can never reach the form model.
 */
export function configurationSecretDisplayValue(value?: string): string | undefined {
  if (isConfigurationValueRedacted(value))
    return ''
  return value
}

/** Whether the hidden-state mask overlay is visible: only for a redacted value while the input is not focused. */
export function configurationSecretMaskVisible(value: string | undefined, isFocused: boolean): boolean {
  return isConfigurationValueRedacted(value) && !isFocused
}

/** Placeholder of a secret input. A stored redacted value shows the fixed mask instead of a hint. */
export function configurationSecretPlaceholder(value?: string): string | undefined {
  if (isConfigurationValueRedacted(value))
    return undefined
  return value?.trim()
    ? undefined
    : $gettext('Please enter')
}

/**
 * Resolves a native blank edit of a secret input. The remembered stored
 * placeholder comes back, so an untouched echo never drops the key; only the
 * explicit clear control sends the empty string.
 */
export function configurationSecretBlankValue(rememberedPlaceholder: string | undefined): string {
  return rememberedPlaceholder ?? ''
}

/**
 * The remembered stored placeholder after the model changed. A redacted value
 * is remembered for the next native blank, and a typed value keeps the memory
 * so typing then blanking restores the stored placeholder. An explicit clear
 * (an empty string) forgets it, and so does a model reset (undefined, as when
 * a kind change drops a key): a later blank must stay an explicit clear rather
 * than restore a placeholder of a value the model no longer has.
 */
export function configurationSecretRememberedValue(
  remembered: string | undefined,
  value: string | undefined,
): string | undefined {
  if (isConfigurationValueRedacted(value))
    return value
  if (value === '' || value === undefined)
    return undefined
  return remembered
}

/** The value of an explicit clear: the key stays present with an empty string, so the host can tell it from an untouched echo. */
export function clearConfigurationSecretValue(): string {
  return ''
}

/**
 * Sent value of a secret input edit. A blank keeps a redacted value, so an
 * untouched echo does not clear the stored credential; every other blank
 * writes the explicit empty string rather than dropping the key; a typed
 * value replaces it.
 */
export function updateConfigurationSecretValue(
  current: string | undefined,
  value: string | number | null | undefined,
): string {
  if (value === undefined || value === null || value === '') {
    if (isConfigurationValueRedacted(current))
      return current ?? ''
    return clearConfigurationSecretValue()
  }
  return String(value)
}

/** Turns the stored JSON array string of a list field into the rows the form edits. Absent, malformed and non-array values render as no rows; the plugin owns the shape errors. */
export function parseConfigurationList(value?: string): string[] {
  if (!value)
    return []
  try {
    const parsed = JSON.parse(value)
    return Array.isArray(parsed)
      ? parsed.filter((item): item is string => typeof item === 'string')
      : []
  }
  catch {
    return []
  }
}

/**
 * Whether the list control can edit a stored value: an absent or blank value
 * is an empty list, and a JSON array whose every item is a string is the list
 * encoding. Any other value, including a JSON array with a non-string item,
 * is opaque to the form: a shape only the plugin understands, so it must stay
 * verbatim rather than parse into no rows and then be emptied by the next edit.
 */
export function isConfigurationListValue(value?: string): boolean {
  if (!value || !value.trim())
    return true
  try {
    const parsed = JSON.parse(value)
    return Array.isArray(parsed) && parsed.every(item => typeof item === 'string')
  }
  catch {
    return false
  }
}

/** Stores the rows as one config string. An empty list returns undefined so the caller deletes the key. */
export function serializeConfigurationList(list: string[]): string | undefined {
  return list.length === 0
    ? undefined
    : JSON.stringify(list)
}

/**
 * Decides the stored value after the list control edits `current`. Rows are
 * stored as one JSON array string, and zero rows delete the key (undefined).
 * A current value that is not a list value is returned verbatim, so an opaque
 * string is never dropped by an empty row set; only a real list value may be
 * deleted.
 *
 * With clearOnEmpty the editor of a stored secret list keeps an explicit
 * clear instead: zero rows of a real list value store the empty string, which
 * the deploy target host tells apart from an untouched echo and accepts as the
 * clear. Omitting the key instead would make a save that cleared the rows fail
 * with error 55214, because the host refuses to drop a masked stored value it
 * did not see cleared.
 */
export function updateConfigurationList(
  current: string | undefined,
  list: string[],
  clearOnEmpty = false,
): string | undefined {
  if (list.length > 0)
    return serializeConfigurationList(list)
  if (clearOnEmpty && isConfigurationListValue(current))
    return clearConfigurationSecretValue()
  return isConfigurationListValue(current)
    ? undefined
    : current
}

/** Mirrors plugin.ConfigurationValueMissing: a blank value is empty whatever the type, and a list is empty when it holds no non-blank string. Malformed values are left to the plugin. */
export function isConfigurationFieldEmpty(fieldType: ConfigurationFieldType | undefined, value?: string): boolean {
  if (!value || !value.trim())
    return true
  if (fieldType !== 'list')
    return false
  try {
    const parsed = JSON.parse(value)
    if (parsed === null)
      return true
    return Array.isArray(parsed) && !parsed.some(item => typeof item === 'string' && item.trim() !== '')
  }
  catch {
    return false
  }
}
