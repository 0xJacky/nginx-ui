import type { HealthCheckConfig } from '../src/api/site_navigation'
import { describe, expect, test } from 'bun:test'
import { applyBulkSiteAlerts } from '../src/views/dashboard/bulkSiteAlerts'

const alert = {
  enabled: true,
  status_codes: [429, 503],
  network_errors: false,
  failure_threshold: 4,
  recovery_enabled: false,
  cooldown_seconds: 0,
  external_notify_ids: [5, 9],
}

const httpSite: HealthCheckConfig = {
  health_check_enabled: false,
  check_interval: 60,
  timeout: 5,
  user_agent: 'status',
  max_redirects: 0,
  follow_redirects: false,
  check_favicon: false,
  health_check_config: {
    protocol: 'https',
    target_url: 'https://internal.example/status',
    click_url: 'https://example.com',
    method: 'POST',
    headers: { Accept: 'application/json' },
    body: '{}',
    path: '/status',
    expected_status: [200, 204],
    expected_text: 'ok',
    not_expected_text: 'error',
    validate_ssl: false,
    verify_hostname: true,
    dns_resolver: '127.0.0.1',
    source_ip: '192.0.2.1',
    client_cert: '/client.crt',
    client_key: '/client.key',
  },
}

const pluginSite: HealthCheckConfig = {
  health_check_enabled: true,
  check_interval: 90,
  timeout: 15,
  user_agent: 'probe',
  max_redirects: 2,
  follow_redirects: true,
  check_favicon: true,
  health_check_config: {
    protocol: 'grpcs',
    grpc_service: 'health.v1',
    grpc_method: 'Check',
  },
  probe_kind: 'plugin:api-test',
  probe_config: { port: '6379', host: 'cache.example' },
  health_check_alert: {
    ...alert,
    status_codes: [500],
    external_notify_ids: [7],
  },
}

function fakeApi() {
  const sites = new Map([
    [1, httpSite],
    [2, pluginSite],
  ])
  const calls: string[] = []
  const api = {
    async getHealthCheck(id: number) {
      calls.push(`get ${id}`)
      const config = sites.get(id)
      if (!config)
        throw new Error('Site unavailable')
      return {
        ...structuredClone(config),
        id,
        custom_order: 12,
      }
    },
    async updateHealthCheck(id: number, config: HealthCheckConfig) {
      calls.push(`save ${id}`)
      sites.set(id, structuredClone(config))
      return { message: 'Saved', sync_results: [] }
    },
  }
  return { api, sites, calls }
}

describe('applyBulkSiteAlerts', () => {
  test('replaces only the alert once per site, then disables using each fresh set of rules and channels', async () => {
    const { api, sites, calls } = fakeApi()
    const result = await applyBulkSiteAlerts(api, [1, 2, 1], alert)

    expect(result).toEqual({ failedIds: [], syncWarnings: [] })
    expect(calls).toEqual(['get 1', 'save 1', 'get 2', 'save 2'])
    expect(sites.get(1)).toEqual({ ...httpSite, health_check_alert: alert })
    expect(sites.get(2)).toEqual({ ...pluginSite, health_check_alert: alert })

    const custom = {
      ...alert,
      external_notify_ids: [13],
      network_errors: true,
      status_codes: [502],
      cooldown_seconds: 120,
    }
    sites.set(2, { ...pluginSite, health_check_alert: custom })
    await applyBulkSiteAlerts(api, [1, 2], { ...alert, enabled: false })

    expect(sites.get(1)).toEqual({
      ...httpSite,
      health_check_alert: { ...alert, enabled: false },
    })
    expect(sites.get(2)).toEqual({
      ...pluginSite,
      health_check_alert: { ...custom, enabled: false },
    })
  })

  test('does not write disabled or missing alerts when disabling', async () => {
    const { api, sites, calls } = fakeApi()
    const disabled = { ...alert, enabled: false }
    sites.set(2, { ...pluginSite, health_check_alert: disabled })
    await applyBulkSiteAlerts(api, [1, 2], disabled)
    expect(calls).toEqual(['get 1', 'get 2'])
  })

  test('stops on 2FA cancellation and reports whether an earlier site was saved', async () => {
    const cancelledError = { scope: 'auth', code: 'two_factor_cancelled', message: '' }
    for (const hasSaved of [false, true]) {
      const { api, calls } = fakeApi()
      const result = await applyBulkSiteAlerts({
        ...api,
        async updateHealthCheck(id, config) {
          if (id === 2) {
            calls.push('cancel 2')
            return Promise.reject(cancelledError)
          }
          return api.updateHealthCheck(id, config)
        },
      }, [1, 2, 3], { ...alert, enabled: hasSaved })

      expect(calls).toEqual(hasSaved
        ? ['get 1', 'save 1', 'get 2', 'cancel 2']
        : ['get 1', 'get 2', 'cancel 2'])
      expect(result).toEqual({
        cancelled: true,
        hasSaved,
        failedIds: [],
        syncWarnings: [],
      })
    }
  })

  test('skips writes after failed reads and continues after failed saves', async () => {
    const { api, sites, calls } = fakeApi()
    const result = await applyBulkSiteAlerts({
      ...api,
      async updateHealthCheck(id, config) {
        if (id === 1) {
          calls.push('failed save 1')
          throw new Error('Save failed')
        }
        return api.updateHealthCheck(id, config)
      },
    }, [3, 1, 2], alert)

    expect(calls).toEqual([
      'get 3',
      'get 1',
      'failed save 1',
      'get 2',
      'save 2',
    ])
    expect(result).toEqual({
      failedIds: [3, 1],
      syncWarnings: [],
    })
    expect(sites.get(2)?.health_check_alert).toEqual(alert)
  })

  test('reports failed node synchronization separately from local failures', async () => {
    const { api, sites } = fakeApi()
    const result = await applyBulkSiteAlerts({
      ...api,
      async updateHealthCheck(id, config) {
        const saved = await api.updateHealthCheck(id, config)
        return {
          ...saved,
          sync_results: [
            { node: 'east', success: true },
            { node: 'west', success: false },
          ],
        }
      },
    }, [1, 3], alert)

    expect(sites.get(1)?.health_check_alert).toEqual(alert)
    expect(result).toEqual({
      failedIds: [3],
      syncWarnings: [
        { id: 1, node: 'west' },
      ],
    })
  })
})
