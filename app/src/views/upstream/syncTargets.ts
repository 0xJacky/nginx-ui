import type { ManagedUpstreamDetail, ManagedUpstreamSyncRequest } from '@/api/upstream'

// The nodes a group syncs to, as the form edits them. They are the deploy
// targets of the group's file, shared with Manage Configs.
export interface SyncTargets {
  nodeIds: number[]
  overwrite: boolean
}

/**
 * The form's starting point. Overwrite only means something together with
 * chosen nodes; a group without any starts with it on, because every change
 * after the first one has to replace the file on the node.
 */
export function initialSyncTargets(detail?: Pick<ManagedUpstreamDetail, 'sync_node_ids' | 'sync_overwrite'>): SyncTargets {
  const nodeIds = [
    ...(detail?.sync_node_ids ?? []),
  ]
  return {
    nodeIds,
    overwrite: nodeIds.length > 0
      ? !!detail?.sync_overwrite
      : true,
  }
}

function hasSameNodes(a: number[], b: number[]): boolean {
  return a.length === b.length && a.every(id => b.includes(id))
}

/**
 * The request fields for the targets, empty when the operator left them alone:
 * the backend then keeps what is stored, so saving the servers never touches
 * targets that were set elsewhere.
 */
export function syncTargetsPayload(initial: SyncTargets, current: SyncTargets): ManagedUpstreamSyncRequest {
  const isUnchanged = hasSameNodes(initial.nodeIds, current.nodeIds)
    && (current.nodeIds.length === 0 || initial.overwrite === current.overwrite)
  if (isUnchanged)
    return {}
  return {
    sync_node_ids: [...current.nodeIds],
    sync_overwrite: current.nodeIds.length > 0 && current.overwrite,
  }
}
