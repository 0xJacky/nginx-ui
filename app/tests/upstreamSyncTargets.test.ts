import { describe, expect, test } from 'bun:test'
import { initialSyncTargets, syncTargetsPayload } from '@/views/upstream/syncTargets'

describe('initialSyncTargets', () => {
  test('a group without nodes starts with overwrite on', () => {
    expect(initialSyncTargets()).toEqual({ nodeIds: [], overwrite: true })
    expect(initialSyncTargets({ sync_node_ids: [], sync_overwrite: false })).toEqual({ nodeIds: [], overwrite: true })
  })

  test('a group with nodes keeps its stored choice', () => {
    expect(initialSyncTargets({
      sync_node_ids: [1, 2],
      sync_overwrite: false,
    })).toEqual({
      nodeIds: [1, 2],
      overwrite: false,
    })
  })
})

describe('syncTargetsPayload', () => {
  test('sends nothing while the operator left the targets alone', () => {
    const none = initialSyncTargets()
    expect(syncTargetsPayload(none, { nodeIds: [], overwrite: false })).toEqual({})
    const chosen = {
      nodeIds: [1, 2],
      overwrite: true,
    }
    expect(syncTargetsPayload(chosen, {
      nodeIds: [2, 1],
      overwrite: true,
    })).toEqual({})
  })

  test('sends a changed selection or overwrite choice', () => {
    const chosen = {
      nodeIds: [1],
      overwrite: true,
    }
    expect(syncTargetsPayload(initialSyncTargets(), chosen)).toEqual({
      sync_node_ids: [1],
      sync_overwrite: true,
    })
    expect(syncTargetsPayload(chosen, {
      nodeIds: [1],
      overwrite: false,
    })).toEqual({
      sync_node_ids: [1],
      sync_overwrite: false,
    })
  })

  test('clearing the nodes clears overwrite, which would also affect inherited ones', () => {
    expect(syncTargetsPayload({
      nodeIds: [1],
      overwrite: true,
    }, {
      nodeIds: [],
      overwrite: true,
    })).toEqual({ sync_node_ids: [], sync_overwrite: false })
  })
})
