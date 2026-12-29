import type { SyncSummary } from '../src/api/cluster_sync'
import { beforeEach, describe, expect, mock, test } from 'bun:test'

const shown: { kind: string, title: string, description?: string }[] = []

function record(kind: string) {
  return (content: string | { title: string, description: string }) => {
    shown.push(typeof content === 'string'
      ? { kind, title: content }
      : { kind, title: content.title, description: content.description })
  }
}

Object.assign(globalThis, {
  $gettext: (message: string, params: Record<string, string> = {}) =>
    message.replace(/%\{(\w+)\}/g, (_, name: string) => params[name]),
  useGlobalApp: () => ({
    message: {
      info: record('info'),
      success: record('success'),
    },
    notification: {
      warning: record('warning'),
      error: record('error'),
    },
  }),
})
void mock.module('@/api/cluster_sync', () => ({
  SYNC_TASK_EVENT: 'sync_task',
  getSyncTask: () => Promise.reject(new Error('unused')),
}))
void mock.module('@/pinia', () => ({
  useWebSocketEventBusStore: () => ({}),
}))

const { useClusterSync } = await import('../src/composables/useClusterSync')

function report(summary: Partial<SyncSummary>) {
  shown.length = 0
  useClusterSync().report({
    total: 0,
    succeeded: 0,
    failed: 0,
    results: [],
    ...summary,
  })
  expect(shown).toHaveLength(1)
  return shown[0]
}

function result(node: string, extra = {}) {
  return {
    node,
    name: 'site.conf',
    success: true,
    ...extra,
  } as SyncSummary['results'][number]
}

describe('cluster sync report', () => {
  beforeEach(() => {
    shown.length = 0
  })

  test('a clean run is one short message', () => {
    expect(report({
      total: 2,
      succeeded: 2,
      results: [
        result('a'),
        result('b'),
      ],
    })).toEqual({
      kind: 'success',
      title: 'Synchronized 2 items successfully',
    })
    expect(report({}).kind).toBe('info')
  })

  test('a run that only skipped files is not a success', () => {
    const { kind, title, description } = report({
      skipped: [
        { path: 'notes.txt', reason: 'unsupported_type' },
        { path: 'big.conf', reason: 'too_large' },
      ],
    })
    expect(kind).toBe('warning')
    expect(title).toBe('Nothing was synchronized, 2 files were skipped')
    expect(description).toBe('notes.txt (unsupported file type)\nbig.conf (larger than 5 MB)')
  })

  test('files a node kept are named', () => {
    const { kind, description } = report({
      total: 1,
      succeeded: 1,
      results: [
        result('edge', {
          skipped_existing: 1,
          skipped_paths: ['ssl/site.key'],
        }),
      ],
    })
    expect(kind).toBe('warning')
    expect(description).toBe('edge: 1 existing files were not overwritten (ssl/site.key)')
  })

  test('a failure names the node and the reason, next to what was skipped', () => {
    const { kind, title, description } = report({
      total: 2,
      succeeded: 1,
      failed: 1,
      results: [
        result('a'),
        result('b', { success: false, error: 'connection refused' }),
      ],
      skipped: [
        { path: 'blob.pem', reason: 'not_text' },
      ],
    })
    expect(kind).toBe('error')
    expect(title).toBe('Synchronization finished with 1 failures')
    expect(description).toBe('b: site.conf - connection refused\n\nSkipped files:\nblob.pem (not a text file)')
  })

  test('long lists are cut and say so', () => {
    const { description } = report({
      skipped: Array.from({ length: 8 }, (_, index) => ({ path: `${index}.txt`, reason: 'unsupported_type' as const })),
    })
    expect(description?.split('\n')).toHaveLength(6)
    expect(description).toEndWith('and 3 more')
  })
})
