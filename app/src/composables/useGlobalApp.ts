import { message as antMessage, notification as antNotification, Modal } from 'antdv-next'
import { useAppStore } from '@/pinia'

/**
 * Global composable for the antdv-next App context
 * Provides message, modal, and notification APIs with fallback
 *
 * Message always uses antdv-next's static singleton so the app, the HTTP
 * interceptor and curd share one message list. The contextual holder from
 * App.useApp() renders a second fixed message root at the same position and
 * overlaps the static one. App.vue publishes the light/dark theme to the static
 * holders through ConfigProvider.config. Modal and notification stay contextual.
 */
export function useGlobalApp() {
  const appStore = useAppStore()

  const { modal, notification } = storeToRefs(appStore)

  return {
    message: readonly(antMessage),
    modal: readonly(modal.value || Modal),
    notification: readonly(notification.value || antNotification),
  }
}

/**
 * Legacy compatibility - mimics App.useApp() behavior
 * @deprecated Use useGlobalApp() instead
 */
export function useApp() {
  return useGlobalApp()
}
