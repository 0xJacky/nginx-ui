import type { NgxDirective } from '@/api/ngx'
import type { ListenDefaults } from '@/api/template'

/** The listen params generated servers use when no address is configured. */
export const DEFAULT_LISTEN: ListenDefaults = {
  http: ['80', '[::]:80'],
  https: ['443 ssl', '[::]:443 ssl'],
}

function getListenPort(params: string) {
  const firstToken = params.trim().split(/\s+/)[0]?.replace(/;$/, '')
  if (!firstToken)
    return ''

  const ipv6Port = firstToken.match(/^\[[^\]]+\]:(\d+)$/)
  if (ipv6Port)
    return ipv6Port[1]

  const port = firstToken.match(/(?:^|:)(\d+)$/)
  return port?.[1] ?? ''
}

export function hasTLSListen(params: string) {
  const tokens = params.trim().split(/\s+/).map(token => token.replace(/;$/, ''))
  return getListenPort(params) === '443' && tokens.includes('ssl')
}

export function isIPv6Listen(params: string) {
  return params.trim().startsWith('[')
}

/**
 * Inserts at the top of directives the TLS listens of httpsListen whose
 * address family has no TLS listen yet, IPv4 first. An existing listen on 443
 * with ssl is kept as it is, whatever address it binds.
 */
export function addMissingTLSListens(directives: NgxDirective[], httpsListen: string[] = DEFAULT_LISTEN.https) {
  const hasIPv4TLSListen = directives.some(v => v.directive === 'listen' && hasTLSListen(v.params) && !isIPv6Listen(v.params))
  const hasIPv6TLSListen = directives.some(v => v.directive === 'listen' && hasTLSListen(v.params) && isIPv6Listen(v.params))

  const missing = httpsListen
    .filter(params => isIPv6Listen(params)
      ? !hasIPv6TLSListen
      : !hasIPv4TLSListen)
    .map(params => ({ directive: 'listen', params }))

  directives.splice(0, 0, ...missing)
}
