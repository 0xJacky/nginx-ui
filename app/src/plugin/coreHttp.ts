import type { http } from '@uozi-admin/request'
import type { DnsCredentialSummary } from '@/components/DnsCredentialEditor/dnsCredentialSummaries'

/** Permission a plugin needs before `registry.coreHttp` reaches the host API. */
export const CORE_API_PERMISSION = 'core_api'

type CoreHttp = typeof http

/**
 * Builds a client whose every call logs `message` once and then rejects with
 * it. A bundle may swallow the rejection, so the warning stays in the console.
 */
function guardedCoreHttp(message: string): CoreHttp {
  let warned = false

  function guard<Method extends keyof CoreHttp>(_method: Method): CoreHttp[Method] {
    return ((..._args: Parameters<CoreHttp[Method]>) => {
      if (!warned) {
        warned = true
        console.warn(message)
      }
      return Promise.reject(new Error(message))
    }) as CoreHttp[Method]
  }

  return {
    get: guard('get'),
    post: guard('post'),
    put: guard('put'),
    delete: guard('delete'),
    patch: guard('patch'),
  }
}

export interface CoreHttpOptions {
  /**
   * Answers `get('/dns_credentials')` of a plugin without `core_api`, see
   * `dnsCredentialsShim`.
   */
  listDnsCredentials?: () => Promise<DnsCredentialSummary[]>
}

/** Whether `url` is the DNS credential list, with or without a query. */
function isDnsCredentialList(url: string): boolean {
  return url.split('?')[0].replace(/^\.?\/+/, '').replace(/\/+$/, '') === 'dns_credentials'
}

/**
 * Lets DNS-01 releases from before `listDnsCredentials` keep their credential
 * picker: such a release pages `GET /dns_credentials` through
 * `registry.coreHttp` without `core_api`. The list is answered from
 * `listDnsCredentials`, so it carries no secrets, and without pagination, so
 * the plugin stops after the first page. Every other call still rejects.
 */
function dnsCredentialsShim(
  denied: CoreHttp,
  listDnsCredentials: () => Promise<DnsCredentialSummary[]>,
): CoreHttp {
  return {
    ...denied,
    get: ((url: string, config?: Parameters<CoreHttp['get']>[1]) => isDnsCredentialList(url)
      ? listDnsCredentials().then(data => ({ data }))
      : denied.get(url, config)) as CoreHttp['get'],
  }
}

/**
 * The host API client for a plugin whose approved permissions are
 * `permissions`.
 *
 * A plugin without `core_api` gets a client whose every call rejects, except
 * `GET /dns_credentials` when `options.listDnsCredentials` answers it. Bundles
 * run in the host page and can send their own requests, so this keeps honest
 * plugins to their declarations; it is not a security boundary against a
 * malicious one.
 */
export function coreHttpFor(
  pluginId: string,
  permissions: readonly string[] | undefined,
  client: CoreHttp,
  options: CoreHttpOptions = {},
): CoreHttp {
  if (permissions?.includes(CORE_API_PERMISSION))
    return client

  const denied = guardedCoreHttp(
    `[plugin] ${pluginId}: registry.coreHttp needs the ${CORE_API_PERMISSION} permission`,
  )

  return options.listDnsCredentials
    ? dnsCredentialsShim(denied, options.listDnsCredentials)
    : denied
}
