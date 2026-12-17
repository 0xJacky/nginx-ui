import type { HookAPI } from 'antdv-next/dist/modal/useModal/types'
import type { NotificationInstance } from 'antdv-next/dist/notification/interface'

export const useAppStore = defineStore('app', () => {
  const modal = ref<HookAPI>()
  const notification = ref<NotificationInstance>()

  function setAppContext(context: {
    modal: HookAPI
    notification: NotificationInstance
  }) {
    modal.value = context.modal
    notification.value = context.notification
  }

  function clearAppContext() {
    modal.value = undefined
    notification.value = undefined
  }

  return {
    modal: readonly(modal),
    notification: readonly(notification),
    setAppContext,
    clearAppContext,
  }
})
