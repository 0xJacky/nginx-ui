import type { UpgradeOptions } from '@/lib/upgrade'
import upgrade from '@/api/upgrade'
import use2FAModal from '@/components/TwoFA/use2FAModal'
import { runUpgrade } from '@/lib/upgrade'
import { openSecureWebSocket } from '@/lib/websocket'
import { useSettingsStore } from '@/pinia'

interface PerformUpgradeOptions extends Pick<UpgradeOptions, 'control' | 'target' | 'onLog' | 'onProgress'> {
  nodeId?: number
  secureSessionId: string
}

export function useUpgrade() {
  const settings = useSettingsStore()
  const { open: authorize } = use2FAModal()
  const controller = new AbortController()
  onScopeDispose(() => controller.abort())

  function perform(options: PerformUpgradeOptions) {
    const nodeId = options.nodeId ?? settings.node.id ?? 0
    const secureSessionId = options.secureSessionId
    return runUpgrade({
      ...options,
      signal: controller.signal,
      readVersion: signal => upgrade.current_version(nodeId, signal),
      connect(callbacks) {
        let closed = false
        let close: (() => void) | undefined
        openSecureWebSocket('/api/upgrade/perform', secureSessionId, {
          autoClose: false,
          onConnected: callbacks.onConnected,
          onMessage: (_socket, event) => callbacks.onMessage(event.data),
          onDisconnected: callbacks.onDisconnected,
          onError: callbacks.onError,
        }, {
          x_node_id: String(nodeId),
        }).then(connection => {
          if (closed)
            connection.close()
          else
            close = connection.close
        }).catch(callbacks.onError)
        return () => {
          closed = true
          close?.()
        }
      },
    })
  }

  return { authorize, perform }
}
