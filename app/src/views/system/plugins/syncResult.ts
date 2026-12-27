import type { PluginNodeResult } from '@/api/plugin_sync'

/**
 * Sums up a sync run. A node that opted out reports success without being
 * synced, and a disabled node is missing from the results, so a run can reach
 * no node at all.
 */
export function summarizeSync(results: PluginNodeResult[]): { type: 'success' | 'warning', text: string } {
  if (results.some(result => !result.success)) {
    return {
      type: 'warning',
      text: $gettext('Some nodes could not be synchronized'),
    }
  }

  const synced = results.filter(result => result.state !== 'opted_out').length
  if (synced === 0) {
    return {
      type: 'warning',
      text: $gettext('The plugin was not synchronized to any node'),
    }
  }

  return {
    type: 'success',
    text: $gettext('Plugin synchronized to %{count} node(s)', {
      count: String(synced),
    }),
  }
}
