import type { Cert } from '../src/api/cert'
import type { ReplacePair, ReplacePreview, ReplaceReason, ReplaceTarget } from '../src/api/cert_replace'
import { describe, expect, test } from 'bun:test'
import { ConfigStatus } from '../src/constants'
import {
  canReplaceOnTargets,
  filterRows,
  normalizeSelection,
  replaceReasonLabel,
  selectedRows,
  toReplaceRequest,
  toReplaceRows,
  uncoveredNames,
  usedCertificates,
} from '../src/views/certificate/components/replace/replaceTargets'

Object.assign(globalThis, {
  $gettext: (message: string) => message,
})

function pair(id: number, values: Partial<ReplacePair> = {}): ReplacePair {
  return {
    id,
    server: 0,
    server_names: ['example.com'],
    certificate: '/ssl/old.cer',
    certificate_key: '/ssl/old.key',
    state: 'ready',
    ...values,
  }
}

function target(name: string, pairs: ReplacePair[], values: Partial<ReplaceTarget> = {}): ReplaceTarget {
  return {
    kind: 'site',
    name,
    status: ConfigStatus.Enabled,
    remote_deploy: false,
    loaded: true,
    sync_nodes: 0,
    revision: `revision-${name}`,
    pairs,
    ...values,
  }
}

function rowsOf(...targets: ReplaceTarget[]) {
  return toReplaceRows({ targets } as ReplacePreview)
}

describe('replacing a certificate on sites and streams', () => {
  test('only ready certificates of a changeable file can be selected, and come first', () => {
    const rows = rowsOf(
      target('maintenance', [
        pair(0),
      ], { reason: 'maintenance' }),
      target('broken', [], { reason: 'unreadable' }),
      target('dual', [
        pair(0),
        pair(1, { state: 'blocked', reason: 'key_algorithm' }),
        pair(2, { server: 1, state: 'current' }),
      ]),
    )
    expect(rows.map(row => [row.key, row.selectable, row.reason])).toEqual([
      ['site:dual:0', true, undefined],
      ['site:maintenance:0', false, 'maintenance'],
      ['site:broken', false, 'unreadable'],
      ['site:dual:1', false, 'key_algorithm'],
      ['site:dual:2', false, undefined],
    ])
    expect(toReplaceRows()).toEqual([])
  })

  test('a site and a stream of the same name stay apart', () => {
    const rows = rowsOf(target('tls', [
      pair(0),
    ]), target('tls', [
      pair(0),
    ], { kind: 'stream' }))
    const chosen = selectedRows(rows, ['stream:tls:0'])
    expect(toReplaceRequest(chosen, false)).toEqual({
      targets: [
        {
          kind: 'stream',
          name: 'tls',
          revision: 'revision-tls',
          pairs: [0],
        },
      ],
      accept_uncovered_names: false,
    })
  })

  test('a server block keeps one selected certificate, the latest', () => {
    const rows = rowsOf(target('a', [
      pair(0),
      pair(1, { certificate: '/ssl/other.cer' }),
      pair(2, { server: 1 }),
    ]))
    const [first, second, other] = rows.map(row => row.key)
    expect(normalizeSelection(rows, [first, other], [])).toEqual([first, other])
    expect(normalizeSelection(rows, [first, second, other], [first, other])).toEqual([second, other])
    expect(normalizeSelection(rows, [first, second], [second])).toEqual([first])
    expect(normalizeSelection(rows, [], [first])).toEqual([])
    // Selecting all rows again and again keeps the choice.
    expect(normalizeSelection(rows, [first, second, other], [first], true)).toEqual([first, other])
    expect(normalizeSelection(rows, [first, second, other], [second], true)).toEqual([second, other])
    expect(normalizeSelection(rows, [first, second], [], true)).toEqual([first])
  })

  test('a row that cannot be replaced is never selected or sent', () => {
    const rows = rowsOf(target('a', [
      pair(0, { state: 'blocked', reason: 'include' }),
    ]))
    expect(normalizeSelection(rows, ['site:a:0', 'site:gone:0'], [])).toEqual([])
    expect(selectedRows(rows, ['site:a:0'])).toEqual([])
  })

  test('the pairs of one file are sent together', () => {
    const rows = rowsOf(target('a', [
      pair(0),
      pair(3, { server: 2 }),
    ]), target('b', [
      pair(1),
    ]))
    expect(toReplaceRequest(selectedRows(rows, rows.map(row => row.key)), true)).toEqual({
      targets: [
        {
          kind: 'site',
          name: 'a',
          revision: 'revision-a',
          pairs: [0, 3],
        },
        {
          kind: 'site',
          name: 'b',
          revision: 'revision-b',
          pairs: [1],
        },
      ],
      accept_uncovered_names: true,
    })
  })

  test('the rows can be filtered by the certificate in use and by name', () => {
    const rows = rowsOf(
      target('a.conf', [
        pair(0, { certificate_name: 'Old' }),
      ]),
      target('b.conf', [
        pair(0, {
          certificate: '/ssl/b.cer',
          server_names: ['shop.example.com'],
        }),
      ]),
      target('c.conf', [
        pair(0, { certificate: '$name.cer', state: 'blocked', reason: 'variable' }),
      ]),
    )
    expect(usedCertificates(rows)).toEqual([
      { value: '/ssl/old.cer', label: 'Old (/ssl/old.cer)' },
      { value: '/ssl/b.cer', label: '/ssl/b.cer' },
    ])
    expect(filterRows(rows, '/ssl/old.cer').map(row => row.target.name)).toEqual(['a.conf'])
    expect(filterRows(rows, undefined, 'SHOP').map(row => row.target.name)).toEqual(['b.conf'])
    expect(filterRows(rows, undefined, 'c.conf')).toHaveLength(1)
    expect(filterRows(rows)).toHaveLength(3)
  })

  test('uncovered names are listed once', () => {
    const rows = rowsOf(
      target('a', [
        pair(0, {
          uncovered_names: ['www.example.com'],
        }),
      ]),
      target('b', [
        pair(0, {
          uncovered_names: ['www.example.com', 'b.example.com'],
        }),
      ]),
    )
    expect(uncoveredNames(rows)).toEqual(['www.example.com', 'b.example.com'])
  })

  test('every reason has its own text', () => {
    const reasons: ReplaceReason[] = [
      'include',
      'variable',
      'not_a_file',
      'missing_key',
      'outside_server',
      'key_algorithm',
      'unknown_key',
      'maintenance',
      'ingress',
      'enabled_copy',
      'unreadable',
    ]
    expect(new Set(reasons.map(replaceReasonLabel)).size).toBe(reasons.length)
  })

  test('a certificate of another node or without files is not offered', () => {
    const info = {} as Cert['certificate_info']
    expect(canReplaceOnTargets({ certificate_info: info })).toBe(true)
    expect(canReplaceOnTargets({ certificate_info: info, delegated_node_id: 2 })).toBe(false)
    expect(canReplaceOnTargets({ certificate_info: undefined as unknown as Cert['certificate_info'] })).toBe(false)
  })
})
