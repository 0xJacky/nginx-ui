import type { MarketplaceConsentStatus } from '@/api/plugin_marketplace'

/**
 * What the UI shows for the marketplace of a node.
 * - `unknown`: the node did not answer, for example an older node without the
 *   consent endpoint. The pages behave as before and the node decides.
 * - `allowed`: marketplace requests are sent.
 * - `prompt`: an administrator still has to answer the disclosure.
 * - `off`: the marketplace is turned off.
 */
export type MarketplaceConsentView = 'unknown' | 'allowed' | 'prompt' | 'off'

type ConsentFlags = Pick<MarketplaceConsentStatus, 'allowed' | 'prompt'>

export function marketplaceConsentView(status?: ConsentFlags): MarketplaceConsentView {
  if (!status)
    return 'unknown'
  if (status.allowed)
    return 'allowed'
  return status.prompt
    ? 'prompt'
    : 'off'
}

/**
 * Whether the pages may ask the node for the catalog. An unknown state does
 * not hold them back: the node refuses on its own when it has to.
 */
export function mayLoadMarketplace(status?: ConsentFlags): boolean {
  const view = marketplaceConsentView(status)
  return view === 'allowed' || view === 'unknown'
}

/**
 * Hosts of the catalog URLs for the disclosure, in order and without
 * repeats. An address that is not a URL is shown as it is.
 */
export function catalogHosts(sources: readonly string[] = []): string[] {
  const hosts: string[] = []
  for (const source of sources) {
    let host = source
    try {
      host = new URL(source).host || source
    }
    catch {
      // Shown as typed.
    }
    if (host && !hosts.includes(host))
      hosts.push(host)
  }
  return hosts
}
