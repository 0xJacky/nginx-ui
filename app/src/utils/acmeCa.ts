/** Let's Encrypt rejects orders that ask for OCSP Must Staple since this day. */
export const LETS_ENCRYPT_MUST_STAPLE_REJECTED_FROM = '2025-05-07T00:00:00Z'

/** Directory used when neither the ACME user nor the settings name one. */
export const LETS_ENCRYPT_DIRECTORY = 'https://acme-v02.api.letsencrypt.org/directory'

const LETS_ENCRYPT_HOSTS = new Set([
  'acme-v02.api.letsencrypt.org',
  'acme-staging-v02.api.letsencrypt.org',
])

/** Lowercase host of an ACME directory URL, empty when it is not a URL. */
export function caDirectoryHost(caDir: string): string {
  try {
    return new URL(caDir.trim()).hostname.toLowerCase().replace(/\.$/, '')
  }
  catch {
    return ''
  }
}

export function isLetsEncryptDirectory(caDir: string): boolean {
  return LETS_ENCRYPT_HOSTS.has(caDirectoryHost(caDir))
}

/**
 * The directory a certificate is issued through: the ACME user's own one,
 * else the default from the settings, else Let's Encrypt. Undefined while a
 * value it depends on is still unknown.
 */
export function effectiveCaDirectory(userCaDir: string | undefined, defaultCaDir: string | undefined): string | undefined {
  if (userCaDir?.trim())
    return userCaDir.trim()
  if (userCaDir === undefined || defaultCaDir === undefined)
    return undefined
  return defaultCaDir.trim() || LETS_ENCRYPT_DIRECTORY
}
