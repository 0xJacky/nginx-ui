import type { Cert } from '@/api/cert'
import type { ReplacePair, ReplacePreview, ReplaceReason, ReplaceRequest, ReplaceTarget } from '@/api/cert_replace'

/** One certificate of one server block, the unit the user selects. */
export interface ReplaceRow {
  key: string
  target: ReplaceTarget
  /** Missing for a file that cannot be parsed. */
  pair?: ReplacePair
  reason?: ReplaceReason
  selectable: boolean
}

/** A certificate the listed files load now. */
export interface UsedCertificate {
  value: string
  label: string
}

/** A certificate that exists as files on this node can be put into its sites. */
export function canReplaceOnTargets(cert: Pick<Cert, 'delegated_node_id' | 'certificate_info'>): boolean {
  return !cert.delegated_node_id && !!cert.certificate_info
}

/** The rows of the dialog, the selectable ones first. */
export function toReplaceRows(preview?: ReplacePreview): ReplaceRow[] {
  const rows = (preview?.targets ?? []).flatMap((target): ReplaceRow[] => {
    const prefix = `${target.kind}:${target.name}`
    if (!target.pairs.length) {
      return [
        {
          key: prefix,
          target,
          reason: target.reason,
          selectable: false,
        },
      ]
    }
    return target.pairs.map(pair => ({
      key: `${prefix}:${pair.id}`,
      target,
      pair,
      // A pair that is current needs no reason why it cannot be replaced.
      reason: pair.state === 'current'
        ? undefined
        : target.reason ?? pair.reason,
      selectable: !target.reason && pair.state === 'ready',
    }))
  })
  return [
    ...rows.filter(row => row.selectable),
    ...rows.filter(row => !row.selectable),
  ]
}

export function usedCertificateLabel(pair: ReplacePair): string {
  return pair.certificate_name || pair.certificate
}

/** The certificates to filter the rows by, only those that can be replaced. */
export function usedCertificates(rows: ReplaceRow[]): UsedCertificate[] {
  const labels = new Map<string, string>()
  for (const { pair, selectable } of rows) {
    if (pair && selectable) {
      labels.set(pair.certificate, pair.certificate_name
        ? `${pair.certificate_name} (${pair.certificate})`
        : pair.certificate)
    }
  }
  return [...labels].map(([value, label]) => ({ value, label }))
}

export function filterRows(rows: ReplaceRow[], certificate?: string, keyword = ''): ReplaceRow[] {
  const text = keyword.trim().toLowerCase()
  return rows.filter(row => (!certificate || row.pair?.certificate === certificate)
    && (!text
      || row.target.name.toLowerCase().includes(text)
      || !!row.pair?.server_names.some(name => name.toLowerCase().includes(text))))
}

function serverKey(row: ReplaceRow) {
  return `${row.target.kind}:${row.target.name}:${row.pair?.server}`
}

/**
 * Keeps at most one certificate per server block, because a block needs the new
 * certificate once. A row the user selects takes the place of an earlier one,
 * while selecting all rows keeps what is selected already.
 */
export function normalizeSelection(rows: ReplaceRow[], keys: string[], previous: string[], isBulk = false): string[] {
  const wanted = new Set(keys)
  const chosen = new Map<string, ReplaceRow>()
  for (const row of rows) {
    if (!row.selectable || !wanted.has(row.key))
      continue
    const current = chosen.get(serverKey(row))
    const [kept, added] = isBulk
      ? [row, current]
      : [current, row]
    if (!current || (previous.includes(kept!.key) && !previous.includes(added!.key)))
      chosen.set(serverKey(row), row)
  }
  return [
    ...chosen.values(),
  ].map(row => row.key)
}

export function selectedRows(rows: ReplaceRow[], keys: string[]): (ReplaceRow & { pair: ReplacePair })[] {
  return rows.filter((row): row is ReplaceRow & { pair: ReplacePair } =>
    row.selectable && !!row.pair && keys.includes(row.key))
}

/** The server names of the rows the new certificate is not valid for. */
export function uncoveredNames(rows: ReplaceRow[]): string[] {
  return [
    ...new Set(rows.flatMap(row => row.pair?.uncovered_names ?? [])),
  ]
}

export function toReplaceRequest(rows: ReplaceRow[], acceptUncoveredNames: boolean): ReplaceRequest {
  const targets = new Map<ReplaceTarget, number[]>()
  for (const { target, pair } of rows) {
    if (pair) {
      targets.set(target, [
        ...targets.get(target) ?? [],
        pair.id,
      ])
    }
  }
  return {
    targets: [...targets].map(([target, pairs]) => ({
      kind: target.kind,
      name: target.name,
      revision: target.revision,
      pairs,
    })),
    accept_uncovered_names: acceptUncoveredNames,
  }
}

export function replaceReasonLabel(reason: ReplaceReason): string {
  switch (reason) {
    case 'include':
      return $gettext('Set in an included file that other files may share. Change it there.')
    case 'variable':
      return $gettext('The path contains a variable')
    case 'not_a_file':
      return $gettext('The value is not a file path')
    case 'missing_key':
      return $gettext('The server block has no key for this certificate')
    case 'outside_server':
      return $gettext('Set outside a server block, so it also applies to other sites')
    case 'key_algorithm':
      return $gettext('The server block keeps another certificate with the key type of the new one. Nginx serves only one per key type.')
    case 'unknown_key':
      return $gettext('The server block keeps another certificate whose key type cannot be read')
    case 'maintenance':
      return $gettext('The site is in maintenance mode. Turn it off first.')
    case 'ingress':
      return $gettext('An ingress generates this site. Change the ingress instead.')
    case 'enabled_copy':
      return $gettext('Nginx loads a copy of this file instead of a link to it')
    default:
      return $gettext('The file cannot be read or parsed')
  }
}
