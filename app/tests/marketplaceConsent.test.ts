import { describe, expect, test } from 'bun:test'
import { catalogHosts, marketplaceConsentView, mayLoadMarketplace } from '../src/lib/plugin/marketplaceConsent'

describe('marketplaceConsentView', () => {
  test('asks while an administrator still has to answer', () => {
    expect(marketplaceConsentView({ allowed: false, prompt: true })).toBe('prompt')
  })

  test('is allowed once the node sends marketplace requests', () => {
    expect(marketplaceConsentView({ allowed: true, prompt: false })).toBe('allowed')
  })

  test('is off when the marketplace is turned off or was declined', () => {
    expect(marketplaceConsentView({ allowed: false, prompt: false })).toBe('off')
  })

  test('is unknown when the node did not answer', () => {
    expect(marketplaceConsentView(undefined)).toBe('unknown')
  })
})

describe('mayLoadMarketplace', () => {
  test('never asks a node for the catalog before consent or while it is off', () => {
    expect(mayLoadMarketplace({ allowed: false, prompt: true })).toBe(false)
    expect(mayLoadMarketplace({ allowed: false, prompt: false })).toBe(false)
  })

  test('loads for an allowed node and for an older node that has no consent state', () => {
    expect(mayLoadMarketplace({ allowed: true, prompt: false })).toBe(true)
    expect(mayLoadMarketplace(undefined)).toBe(true)
  })
})

describe('catalogHosts', () => {
  test('lists each catalog host once, in order', () => {
    expect(catalogHosts([
      'https://plugins.nginxui.com/v1/index.json',
      'https://catalog.example.com:8443/index.json',
      'https://plugins.nginxui.com/v1/other.json',
    ])).toEqual(['plugins.nginxui.com', 'catalog.example.com:8443'])
  })

  test('keeps an address that is not a URL as typed', () => {
    expect(catalogHosts(['not a url'])).toEqual(['not a url'])
  })

  test('is empty without sources', () => {
    expect(catalogHosts()).toEqual([])
    expect(catalogHosts([])).toEqual([])
  })
})
