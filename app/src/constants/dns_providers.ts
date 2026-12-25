import type { DNSProvider } from '@/api/auto_cert'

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

export function filterAllowedDnsProviders<T extends Pick<DNSProvider, 'code' | 'provider' | 'name' | 'record_management'>>(list: T[]) {
  return list.filter(item => isAllowedDnsProvider(item))
}
