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
 * How the marketplace switch in the preferences behaves for a node.
 * - `setting`: an older node without the consent endpoint. The switch is a
 *   setting saved with the rest of the page, as before.
 * - `answer`: the switch shows whether marketplace requests are sent. The
 *   settings save leaves it alone; it only changes with an answer recorded
 *   through the consent endpoint. It can be turned off while the requests are
 *   allowed, which declines them right away. Otherwise it is read-only and
 *   the requests are allowed in the disclosure, after reading it.
 */
export type MarketplaceSwitchState
  = | { mode: 'setting' }
    | { mode: 'answer', checked: boolean, editable: boolean }

export function marketplaceSwitchState(status?: ConsentFlags): MarketplaceSwitchState {
  const view = marketplaceConsentView(status)
  if (view === 'unknown')
    return { mode: 'setting' }
  const allowed = view === 'allowed'
  return { mode: 'answer', checked: allowed, editable: allowed }
}

// The documentation describes the marketplace requests in these languages,
// each under its own heading; every other language reads the English page.
const DOCS_SECTIONS: Record<string, string> = {
  zh_CN: '/zh_CN/guide/config-plugin#插件市场请求',
  zh_TW: '/zh_TW/guide/config-plugin#外掛市集請求',
}

/** The "Marketplace Requests" section of the documentation. */
export function marketplaceDocsUrl(language: string): string {
  return `https://nginxui.com${DOCS_SECTIONS[language] ?? '/guide/config-plugin#marketplace-requests'}`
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
