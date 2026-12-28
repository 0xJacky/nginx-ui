import type { DNSProvider } from '@/api/auto_cert'
import type { DNSDomain } from '@/api/dns'

// Providers with backend DNS record management implementations.
// This list does not limit ACME DNS-01 credential providers.
export const ALLOWED_DNS_PROVIDER_CODES = [
  'alidns',
  'tencentcloud',
  'cloudflare',
  'azuredns',
  'huaweicloud',
] as const

type DNSProviderIdentifier = Pick<DNSProvider, 'code' | 'provider' | 'name' | 'record_management'> | null

const allowedProviderSet = new Set<string>(ALLOWED_DNS_PROVIDER_CODES)

export function normalizeProviderCode(value?: string | null) {
  return (value ?? '').trim().toLowerCase()
}

export function resolveProviderCode(provider?: DNSProviderIdentifier) {
  if (!provider)
    return ''
  return normalizeProviderCode(provider.code ?? provider.provider ?? provider.name)
}

export function isAllowedDnsProvider(provider?: DNSProviderIdentifier) {
  if (typeof provider?.record_management === 'boolean')
    return provider.record_management
  const code = resolveProviderCode(provider)
  return Boolean(code) && allowedProviderSet.has(code)
}

export function isAllowedDnsProviderCode(value?: string | null) {
  const normalized = normalizeProviderCode(value)
  return Boolean(normalized) && allowedProviderSet.has(normalized)
}

export function isAllowedDnsDomain(domain: DNSDomain, providers: DNSProvider[]) {
  const credential = domain.dns_credential
  if (!credential)
    return false

  const code = normalizeProviderCode(credential.provider_code || credential.provider || credential.name)
  if (!code)
    return false

  const metadata = providers.find(item => resolveProviderCode(item) === code)
  return isAllowedDnsProvider(metadata ?? { code })
}

export function filterAllowedDnsProviders<T extends Pick<DNSProvider, 'code' | 'provider' | 'name' | 'record_management'>>(list: T[]) {
  return list.filter(item => isAllowedDnsProvider(item))
}
