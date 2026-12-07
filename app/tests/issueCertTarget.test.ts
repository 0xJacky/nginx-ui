import type { Cert } from '../src/api/cert'
import type { IssueTargetOptions } from '../src/views/site/site_edit/components/Cert/issueTarget'
import { describe, expect, test } from 'bun:test'

Object.assign(globalThis, {
  $gettext: (message: string) => message,
  location: { protocol: 'https:' },
  window: {
    location: { href: 'https://main.example.com/' },
  },
})

const { resolveIssueTarget } = await import('../src/views/site/site_edit/components/Cert/issueTarget')
const { buildWebSocketUrlWithQuery } = await import('../src/lib/websocket/url')
const { reissueOptions } = await import('../src/views/certificate/certAdvisory')
const { recordIssueOptions } = await import('../src/views/certificate/issueOptions')

const LOCAL = 0
const SELECTED_NODE = 3

/**
 * The URL the issue dialog connects to. useWebSocket() names the selected
 * node in x_node_id, which makes this instance forward the request to it,
 * unless the caller skips the node proxy (src/lib/websocket/index.ts).
 */
function issueUrl(configName: string, options: IssueTargetOptions, selectedNodeId: number) {
  const target = resolveIssueTarget(configName, options, selectedNodeId)
  return new URL(buildWebSocketUrlWithQuery(
    target.endpoint,
    'short-token',
    { 'X-Secure-Session-ID': 'session' },
    target.skipNodeProxy
      ? undefined
      : selectedNodeId,
  ))
}

/** Where the request is handled: the path, and the node it is forwarded to. */
function route(configName: string, options: IssueTargetOptions, selectedNodeId: number) {
  const url = issueUrl(configName, options, selectedNodeId)
  return {
    path: url.pathname,
    forwardedTo: url.searchParams.get('x_node_id'),
  }
}

// The options the three entries of an existing record send: "Renew now" in
// the certificate editor and "Retry" in the certificate list send the shared
// options as they are, the migration guide reissues with OCSP Must Staple off.
const entries = {
  'Renew now and Retry': (cert: Partial<Cert>) => recordIssueOptions(cert as Cert),
  'the reissue of the migration guide': (cert: Partial<Cert>) => reissueOptions(cert as Cert),
}

const ordinaryHttp: Partial<Cert> = {
  name: 'a.example.com',
  filename: 'a.conf',
  domains: ['a.example.com'],
  challenge_method: 'http01',
}

const ordinaryDns: Partial<Cert> = {
  name: 'a.example.com',
  filename: 'a.conf',
  domains: ['a.example.com'],
  challenge_method: 'dns01',
  dns_credential_id: 7,
}

// A certificate the instance holding the record issued for its node 4.
const delegated: Partial<Cert> = {
  name: 'b.example.com',
  filename: 'node:4/b.conf',
  delegated_node_id: 4,
  delegated_config_name: 'b.conf',
  domains: ['b.example.com'],
  challenge_method: 'dns01',
  dns_credential_id: 7,
}

describe('issue target on this instance', () => {
  test('an ordinary record is issued here', () => {
    for (const cert of [ordinaryHttp, ordinaryDns]) {
      for (const build of Object.values(entries)) {
        const options = build(cert)
        expect(route(options.name!, options, LOCAL)).toEqual({
          path: '/api/domain/a.conf/cert',
          forwardedTo: null,
        })
      }
    }
  })

  test('a certificate issued for a node is issued here for that node', () => {
    for (const build of Object.values(entries)) {
      const options = build(delegated)
      expect(route(options.name!, options, LOCAL)).toEqual({
        path: '/api/nodes/4/domain/b.conf/cert',
        forwardedTo: null,
      })
    }
  })

  test('the file name of a certificate issued for a node never becomes the configuration name', () => {
    // The record is stored as node:<id>/<name>, which is no configuration
    // and, with its slash, matches no issue route.
    for (const build of Object.values(entries)) {
      const options = build(delegated)
      expect(options.name).toBe('b.conf')
      expect(options.delegated_node_id).toBe(4)
      for (const selectedNodeId of [LOCAL, SELECTED_NODE])
        expect(route(options.name!, options, selectedNodeId).path).toBe('/api/nodes/4/domain/b.conf/cert')
    }
  })

  test('the request carries the short token and the secure session', () => {
    const options = recordIssueOptions(delegated as Cert)
    const url = issueUrl(options.name!, options, LOCAL)
    expect(url.protocol).toBe('wss:')
    expect(url.searchParams.get('token')).toBe('short-token')
    expect(url.searchParams.get('X-Secure-Session-ID')).toBe('session')
  })
})

describe('issue target with a node selected', () => {
  test('an HTTP-01 record of the node is issued on the node', () => {
    for (const build of Object.values(entries)) {
      const options = build(ordinaryHttp)
      expect(route(options.name!, options, SELECTED_NODE)).toEqual({
        path: '/api/domain/a.conf/cert',
        forwardedTo: '3',
      })
    }
  })

  // The record, its DNS credential and its ACME account are the node's. On
  // the main node the same ids name other credentials, or none.
  for (const [entry, build] of Object.entries(entries)) {
    test(`a DNS-01 record of the node is issued on the node: ${entry}`, () => {
      const options = build(ordinaryDns)
      expect(route(options.name!, options, SELECTED_NODE)).toEqual({
        path: '/api/domain/a.conf/cert',
        forwardedTo: '3',
      })
      expect(options.verify_on).toBe('node')
    })
  }

  test('a new DNS-01 certificate is issued on the main node for the node by default', () => {
    for (const verify_on of [undefined, 'main'] as const) {
      expect(route('a.conf', { challenge_method: 'dns01', verify_on }, SELECTED_NODE)).toEqual({
        path: '/api/nodes/3/domain/a.conf/cert',
        forwardedTo: null,
      })
    }
  })

  test('a new DNS-01 certificate validated on the node is issued on the node', () => {
    expect(route('a.conf', { challenge_method: 'dns01', verify_on: 'node' }, SELECTED_NODE)).toEqual({
      path: '/api/domain/a.conf/cert',
      forwardedTo: '3',
    })
  })

  test('a new HTTP-01 certificate is issued on the node whatever verify_on says', () => {
    for (const verify_on of [undefined, 'main', 'node'] as const) {
      expect(route('a.conf', { challenge_method: 'http01', verify_on }, SELECTED_NODE)).toEqual({
        path: '/api/domain/a.conf/cert',
        forwardedTo: '3',
      })
    }
  })
})

// Main node A manages node 3 (B); B manages its own node 4 (C) and holds a
// certificate it issued for C. With B selected, the record, its DNS
// credential and node 4 are B's: on A, node 4 is unknown or another machine.
describe('issue target for a certificate the selected node issued for its own node', () => {
  test('"Renew now" and "Retry" are forwarded to the selected node, which issues it for its node', () => {
    const options = recordIssueOptions(delegated as Cert)
    expect(route(options.name!, options, SELECTED_NODE)).toEqual({
      path: '/api/nodes/4/domain/b.conf/cert',
      forwardedTo: '3',
    })
  })

  test('the reissue of the migration guide is forwarded to the selected node', () => {
    const options = reissueOptions(delegated as Cert)
    expect(options.must_staple).toBe(false)
    expect(options.keep_renewal_state).toBe(true)
    expect(route(options.name!, options, SELECTED_NODE)).toEqual({
      path: '/api/nodes/4/domain/b.conf/cert',
      forwardedTo: '3',
    })
  })

  test('verify_on does not send it to the main node', () => {
    for (const verify_on of [undefined, 'main', 'node'] as const) {
      const options = {
        ...recordIssueOptions(delegated as Cert),
        verify_on,
      }
      expect(route(options.name!, options, SELECTED_NODE)).toEqual({
        path: '/api/nodes/4/domain/b.conf/cert',
        forwardedTo: '3',
      })
    }
  })

  test('the node of the record is never replaced by the selected node', () => {
    // Node ids are per instance: the selected node can have the id its own
    // node has on it.
    const options = recordIssueOptions({ ...delegated, delegated_node_id: SELECTED_NODE } as Cert)
    expect(route(options.name!, options, SELECTED_NODE)).toEqual({
      path: '/api/nodes/3/domain/b.conf/cert',
      forwardedTo: '3',
    })
  })
})
