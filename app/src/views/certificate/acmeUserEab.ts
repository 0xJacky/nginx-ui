import type { AcmeUser } from '@/api/acme_user'
import { toRaw } from 'vue'
import { PROTECTED_VALUE_PLACEHOLDER } from '@/api/settings'

export type EabKey = 'eab_key_id' | 'eab_hmac_key'

const EAB_KEYS: readonly EabKey[] = ['eab_key_id', 'eab_hmac_key']

/**
 * What happens to the stored EAB credentials when the form is saved:
 * - `kept`: nothing is stored, or the user stays at its CA.
 * - `required`: the CA changes and the server refuses to use them there.
 * - `cleared`: the CA changes and both fields are blank.
 * - `replaced`: the CA changes and both were entered.
 */
export type EabState = 'kept' | 'required' | 'cleared' | 'replaced'

interface LoadedUser {
  /** Undefined while the record is not loaded yet. */
  caDir?: string
  hasStoredEab: boolean
  stored: Pick<AcmeUser, EabKey>
  revealed: Partial<Record<EabKey, string>>
  isOtherCa: boolean
}

// The form edits the record it loaded in place, so what the server sent is
// remembered per record, from before its first change.
const loadedUsers = new WeakMap<object, LoadedUser>()

function loadedUser(formData: AcmeUser): LoadedUser {
  const record = toRaw(formData)
  let loaded = loadedUsers.get(record)
  if (!loaded) {
    loaded = {
      caDir: record.ca_dir,
      hasStoredEab: EAB_KEYS.some(key => Boolean(record[key])),
      stored: { eab_key_id: record.eab_key_id, eab_hmac_key: record.eab_hmac_key },
      revealed: {},
      isOtherCa: false,
    }
    loadedUsers.set(record, loaded)
  }
  return loaded
}

/** Whether the CA directory differs from the stored one; always for a new user. */
export function hasNewCaDir(formData: AcmeUser): boolean {
  return !formData.id || (formData.ca_dir ?? '').trim() !== (loadedUser(formData).caDir ?? '').trim()
}

/** Remembers a credential the server revealed, so it does not pass for an entered one. */
export function rememberRevealedEab(formData: AcmeUser, key: EabKey, value: string) {
  loadedUser(formData).revealed[key] = value
}

/**
 * The state of the EAB credentials of an existing user. Call it before the
 * fields are drawn: once the CA changes, a revealed credential turns back
 * into the stored one, or the form would send it to the new CA, and changing
 * the CA back restores the stored ones.
 */
export function eabState(formData: AcmeUser): EabState {
  const loaded = loadedUser(formData)
  // A user stored without a CA directory uses the default one, which may be
  // another CA by now; the server asks for the credentials then as well.
  const isOtherCa = loaded.hasStoredEab
    && loaded.caDir !== undefined
    && (!loaded.caDir || (formData.ca_dir ?? '').trim() !== loaded.caDir.trim())

  if (isOtherCa && !loaded.isOtherCa) {
    for (const key of EAB_KEYS) {
      if (formData[key] && formData[key] === loaded.revealed[key])
        formData[key] = PROTECTED_VALUE_PLACEHOLDER
    }
  }
  // What was entered or cleared for the other CA is not meant for this one.
  if (!isOtherCa && loaded.isOtherCa)
    Object.assign(formData, loaded.stored)
  loaded.isOtherCa = isOtherCa

  if (!isOtherCa)
    return 'kept'
  if (EAB_KEYS.every(key => !formData[key]))
    return 'cleared'
  if (EAB_KEYS.every(key => formData[key] && formData[key] !== PROTECTED_VALUE_PLACEHOLDER))
    return 'replaced'
  return 'required'
}

export function clearEab(formData: AcmeUser) {
  for (const key of EAB_KEYS)
    formData[key] = ''
}
