import type { DNSDomain } from '../src/api/dns'
import { describe, expect, test } from 'bun:test'
import { isAllowedDnsDomain } from '../src/constants/dns_providers'

function domain(providerCode: string): DNSDomain {
  return {
    id: 1,
    created_at: '',
    updated_at: '',
    domain: 'example.com',
    dns_credential_id: 1,
    dns_credential: {
      id: 1,
      name: 'Account',
      provider: providerCode,
      provider_code: providerCode,
    },
  }
}

describe('site DNS provider filtering', () => {
  test('uses the current plugin capability with normalized provider codes', () => {
    expect(isAllowedDnsDomain(domain(' ExampleDNS '), [
      { code: 'exampledns', record_management: true },
    ])).toBe(true)
    expect(isAllowedDnsDomain(domain('exampledns'), [
      { code: 'exampledns', record_management: false },
    ])).toBe(false)
  })

  test('honors explicit false and falls back to the built-in provider list', () => {
    expect(isAllowedDnsDomain(domain('cloudflare'), [
      { code: 'cloudflare', record_management: false },
    ])).toBe(false)
    expect(isAllowedDnsDomain(domain('cloudflare'), [])).toBe(true)
    expect(isAllowedDnsDomain({
      ...domain('cloudflare'),
      dns_credential: {
        id: 1,
        name: 'Account',
        provider: 'Cloudflare',
        provider_code: '',
      },
    }, [])).toBe(true)
    expect(isAllowedDnsDomain(domain('unknown'), [])).toBe(false)
    expect(isAllowedDnsDomain({
      ...domain('cloudflare'),
      dns_credential: undefined,
    }, [])).toBe(false)
  })
})
