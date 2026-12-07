import type { AutoCertOptions } from '@/api/auto_cert'
import { AutoCertChallengeMethod } from '@/api/auto_cert'

/** Where the issue WebSocket of a certificate connects. */
export interface IssueTarget {
  endpoint: string
  /** Connects to this instance even while a remote node is selected. */
  skipNodeProxy: boolean
}

export type IssueTargetOptions = Pick<AutoCertOptions, 'challenge_method' | 'verify_on' | 'delegated_node_id'>

/**
 * Picks the endpoint that issues a certificate and whether the request skips
 * the node proxy. `selectedNodeId` is the node selected in the node switcher,
 * 0 for this instance. It reads no store, so it can be tested on its own.
 */
export function resolveIssueTarget(
  configName: string,
  options: IssueTargetOptions,
  selectedNodeId: number,
): IssueTarget {
  // A certificate issued for a node belongs to the instance its record was
  // read from: this instance, or the selected node when that node manages
  // nodes of its own. The node id, the DNS credential and the ACME account of
  // the record are only valid there, so the request goes where the record is
  // and that instance issues the certificate for its node.
  if (options.delegated_node_id) {
    return {
      endpoint: `/api/nodes/${options.delegated_node_id}/domain/${configName}/cert`,
      skipNodeProxy: false,
    }
  }

  // With a node selected, DNS-01 can run on this main node instead, which
  // then sends the certificate to the node and keeps renewing it.
  const onMainNode = selectedNodeId > 0
    && options.challenge_method === AutoCertChallengeMethod.dns01
    && (options.verify_on ?? 'main') === 'main'

  return {
    endpoint: onMainNode
      ? `/api/nodes/${selectedNodeId}/domain/${configName}/cert`
      : `/api/domain/${configName}/cert`,
    skipNodeProxy: onMainNode,
  }
}
