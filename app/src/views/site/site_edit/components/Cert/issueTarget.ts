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
  // With a node selected, DNS-01 can run on this main node instead, which
  // then sends the certificate to the node and keeps renewing it.
  // A certificate this instance issued for a node is renewed for it too.
  const nodeId = options.delegated_node_id || selectedNodeId
  const onMainNode = !!options.delegated_node_id || (nodeId > 0
    && options.challenge_method === AutoCertChallengeMethod.dns01
    && (options.verify_on ?? 'main') === 'main')

  return {
    endpoint: onMainNode
      ? `/api/nodes/${nodeId}/domain/${configName}/cert`
      : `/api/domain/${configName}/cert`,
    skipNodeProxy: onMainNode,
  }
}
