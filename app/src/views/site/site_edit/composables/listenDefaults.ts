import type { ListenDefaults } from '@/api/template'
import template from '@/api/template'
import { DEFAULT_LISTEN } from './listenParams'

/**
 * Loads the listen params of the current node. They are not cached, since the
 * settings or the selected node may change between two calls. When the
 * request fails the editor falls back to listening on all interfaces, as it
 * did before the setting existed.
 */
export async function getListenDefaults(): Promise<ListenDefaults> {
  try {
    const defaults = await template.get_listen()
    if (defaults?.http?.length && defaults?.https?.length)
      return defaults
  }
  catch (error) {
    console.error('Failed to load the listen defaults:', error)
  }
  return DEFAULT_LISTEN
}
