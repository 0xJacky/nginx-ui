import type { HealthCheckConfig, siteNavigationApi } from '@/api/site_navigation'
import { isTwoFactorCancelled } from '@/lib/http/error'

type HealthCheckApi = Pick<typeof siteNavigationApi, 'getHealthCheck' | 'updateHealthCheck'>
type SiteAlert = NonNullable<HealthCheckConfig['health_check_alert']>

export async function applyBulkSiteAlerts(api: HealthCheckApi, ids: Iterable<number>, alert: SiteAlert) {
  const failedIds: number[] = []
  const syncWarnings: { id: number, node: string }[] = []
  let hasSaved = false

  for (const id of new Set(ids)) {
    try {
      // The API replaces the whole check. Read each site just before writing
      // to minimize the window for a concurrent edit.
      const current = await api.getHealthCheck(id)
      let nextAlert = alert
      if (!alert.enabled) {
        const previous = current.health_check_alert
        if (!previous?.enabled)
          continue
        nextAlert = { ...previous, enabled: false }
      }

      const response = await api.updateHealthCheck(id, {
        health_check_enabled: current.health_check_enabled,
        check_interval: current.check_interval,
        timeout: current.timeout,
        user_agent: current.user_agent,
        max_redirects: current.max_redirects,
        follow_redirects: current.follow_redirects,
        check_favicon: current.check_favicon,
        health_check_config: current.health_check_config,
        probe_kind: current.probe_kind,
        probe_config: current.probe_config,
        health_check_alert: nextAlert,
      })
      hasSaved = true
      for (const result of response.sync_results ?? []) {
        if (!result.success)
          syncWarnings.push({ id, node: result.node })
      }
    }
    catch (error) {
      if (isTwoFactorCancelled(error)) {
        return {
          cancelled: true,
          hasSaved,
          failedIds,
          syncWarnings,
        }
      }
      failedIds.push(id)
    }
  }

  return { failedIds, syncWarnings }
}
