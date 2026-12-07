import type { Cert } from '../src/api/cert'
import { describe, expect, test } from 'bun:test'

Object.assign(globalThis, {
  $gettext: (message: string) => message,
})

const { recordIssueOptions } = await import('../src/views/certificate/issueOptions')
const { reissueOptions } = await import('../src/views/certificate/certAdvisory')

// A certificate the instance holding the record issued for itself.
const ordinary = {
  id: 11,
  name: 'a.example.com',
  filename: 'a.conf',
  domains: ['a.example.com', '*.a.example.com'],
  key_type: 'P256',
  challenge_method: 'dns01',
  profile: 'shortlived',
  dns_credential_id: 7,
  acme_user_id: 2,
  must_staple: true,
  challenge_config: { credential_id: '7' },
  enable_common_name: true,
  revoke_old: true,
  auto_cert: 1,
  delegated_node_id: 0,
} as unknown as Cert

// A certificate the instance holding the record issued for its node 4.
const delegated = {
  ...ordinary,
  id: 12,
  name: 'b.example.com',
  filename: 'node:4/b.conf',
  domains: ['b.example.com'],
  delegated_node_id: 4,
  delegated_config_name: 'b.conf',
} as unknown as Cert

/** The options as the issue websocket sends them. */
function sent(options: object) {
  return JSON.parse(JSON.stringify(options))
}

describe('options to issue an existing record again', () => {
  test('an ordinary record keeps its settings and is validated where it is', () => {
    expect(sent(recordIssueOptions(ordinary))).toEqual({
      name: 'a.conf',
      verify_on: 'node',
      domains: ['a.example.com', '*.a.example.com'],
      key_type: 'P256',
      challenge_method: 'dns01',
      profile: 'shortlived',
      dns_credential_id: 7,
      acme_user_id: 2,
      must_staple: true,
      challenge_config: { credential_id: '7' },
      enable_common_name: true,
      revoke_old: true,
    })
  })

  test('an HTTP-01 record keeps its settings', () => {
    const options = recordIssueOptions({
      ...ordinary,
      challenge_method: 'http01',
      dns_credential_id: 0,
      challenge_config: undefined,
    } as unknown as Cert)
    expect(options.name).toBe('a.conf')
    expect(options.challenge_method).toBe('http01')
    expect(options.delegated_node_id).toBeUndefined()
  })

  test('a record without a configuration is issued under its name', () => {
    expect(recordIssueOptions({ ...ordinary, filename: '' } as Cert).name).toBe('a.example.com')
  })

  test('a certificate issued for a node names the node and its configuration there', () => {
    expect(sent(recordIssueOptions(delegated))).toEqual({
      name: 'b.conf',
      delegated_node_id: 4,
      domains: ['b.example.com'],
      key_type: 'P256',
      challenge_method: 'dns01',
      profile: 'shortlived',
      dns_credential_id: 7,
      acme_user_id: 2,
      must_staple: true,
      challenge_config: { credential_id: '7' },
      enable_common_name: true,
      revoke_old: true,
    })
  })

  test('a certificate issued for a node falls back to its name, never to its file name', () => {
    const options = recordIssueOptions({ ...delegated, delegated_config_name: '' } as Cert)
    expect(options.name).toBe('b.example.com')
    expect(options.delegated_node_id).toBe(4)
  })

  test('"Renew now" and "Retry" leave the renewal state to the server', () => {
    // Only the migration guide asks to keep a renewal that is off or paused.
    for (const cert of [ordinary, delegated])
      expect('keep_renewal_state' in recordIssueOptions(cert)).toBe(false)
  })

  test('the migration guide reissues with the same options, OCSP Must Staple off', () => {
    for (const cert of [ordinary, delegated]) {
      expect(reissueOptions(cert)).toEqual({
        ...recordIssueOptions(cert),
        must_staple: false,
        keep_renewal_state: true,
      })
    }
  })
})
