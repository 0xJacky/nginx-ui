import type { AxiosRequestConfig } from 'axios'
import type { MaybeRefOrGetter } from 'vue'
import acme_user from '@/api/acme_user'
import settings from '@/api/settings'
import gettext from '@/gettext'
import { effectiveCaDirectory, isLetsEncryptDirectory, LETS_ENCRYPT_MUST_STAPLE_REJECTED_FROM } from '@/utils/acmeCa'
import { formatAdvisoryDate } from '@/views/certificate/certAdvisory'

// Lookups here only decide a hint, so a failure must not raise an error toast.
const quiet = { skipErrHandling: true } as AxiosRequestConfig

/**
 * Whether OCSP Must-Staple can be requested from the certificate authority in
 * effect for the selected ACME user. Let's Encrypt rejects such orders since
 * May 7, 2025. The answer stays true until the CA is known, so a form never
 * changes a stored value on a guess.
 */
export function useMustStapleSupport(acmeUserId: MaybeRefOrGetter<number | null | undefined>) {
  // Undefined while unknown, empty when the settings leave it to the default.
  const defaultCaDir = ref<string>()
  const userCaDirs = reactive(new Map<number, string>())

  settings.get(quiet)
    .then(r => {
      defaultCaDir.value = r.cert?.ca_dir ?? ''
    })
    .catch(() => {})

  watch(() => toValue(acmeUserId), id => {
    if (!id || id <= 0 || userCaDirs.has(id))
      return
    acme_user.getItem(id, undefined, quiet)
      .then(user => {
        userCaDirs.set(id, user.ca_dir ?? '')
      })
      .catch(() => {
        // A missing user falls back to the default CA, as on the server.
        userCaDirs.set(id, '')
      })
  }, { immediate: true })

  const caDir = computed(() => {
    const id = toValue(acmeUserId)
    const userCaDir = id && id > 0
      ? userCaDirs.get(id)
      : ''
    return effectiveCaDirectory(userCaDir, defaultCaDir.value)
  })

  const isSupported = computed(() => !caDir.value || !isLetsEncryptDirectory(caDir.value))

  /** Why the option is off, for the hint under the switch. */
  const unsupportedNote = computed(() => $gettext('Let\'s Encrypt has rejected certificate requests that ask for OCSP Must Staple since %{date}, so the option is off.', {
    date: formatAdvisoryDate(LETS_ENCRYPT_MUST_STAPLE_REJECTED_FROM, gettext.current),
  }))

  return { caDir, isSupported, unsupportedNote }
}
