import type { Cert } from '@/api/cert'

/**
 * Lists every name a certificate record is valid for: its subject name and
 * SANs (DNS names and IP addresses) read from the certificate file, plus the
 * record's own `domains`. The record alone is not enough: an imported
 * certificate stores only its subject name there.
 */
export function certificateNamesOf(cert: Pick<Cert, 'domains' | 'certificate_info'> | undefined | null): string[] {
  if (!cert)
    return []

  const info = cert.certificate_info
  const names = [
    info?.subject_name,
    ...(info?.subject_alt_names ?? []),
    ...(cert.domains ?? []),
  ]
  return [
    ...new Set(names.filter((name): name is string => !!name?.trim()).map(name => name.trim())),
  ]
}

export function isIPv4Address(value: string): boolean {
  const parts = value.split('.')
  return parts.length === 4 && parts.every(part => {
    if (!/^\d{1,3}$/.test(part))
      return false

    const number = Number(part)
    return number >= 0 && number <= 255
  })
}

export function isIPv6Address(value: string): boolean {
  const candidate = value.startsWith('[') && value.endsWith(']')
    ? value.slice(1, -1)
    : value
  if (!candidate.includes(':'))
    return false

  try {
    const url = new URL(`http://[${candidate}]/`)
    return url.hostname.startsWith('[') && url.hostname.endsWith(']')
  }
  catch {
    return false
  }
}

export function isIPAddress(value: string): boolean {
  const candidate = value.trim()
  return isIPv4Address(candidate) || isIPv6Address(candidate)
}

export function splitCertificateIdentifiers(values: string[]): string[] {
  return [
    ...new Set(values.flatMap(value => value.split(/\s+/))
      .map(value => value.trim())
      .filter(value => value && value !== '_')),
  ]
}
