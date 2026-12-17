import type { AxiosInstance } from 'axios'
import axios from 'axios'
import { applyAuthHeaders } from '@/lib/http/interceptors'

/**
 * Client a plugin uses to reach its own backend.
 *
 * It does not go through the core response interceptor on purpose: a plugin
 * owns its payload shape, so it gets plain axios semantics and the host error
 * toasts stay out of the way. Authentication is shared with the core client.
 */
export function createPluginHttp(pluginId: string): AxiosInstance {
  const instance = axios.create({
    baseURL: `./api/plugins/${encodeURIComponent(pluginId)}/http`,
  })

  instance.interceptors.request.use(applyAuthHeaders)

  return instance
}
