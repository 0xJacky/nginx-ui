<script setup lang="ts">
import type { SelectProps } from 'antdv-next'
import type { ExternalNotify } from '@/api/external_notify'
import type { EnhancedHealthCheckConfig, HeaderItem, MonitorTarget, ProbeKindInfo, SiteInfo } from '@/api/site_navigation'
import { CloseOutlined, PlusOutlined } from '@antdv-next/icons'
import { listExternalNotifies } from '@/api/external_notify'
import { siteNavigationApi } from '@/api/site_navigation'
import PluginConfigForm from '@/components/PluginConfigForm'
import { translatePluginText } from '@/plugin/text'
import { applyBulkSiteAlerts } from '../bulkSiteAlerts'
import { isMonitorURL, monitorProtocol } from '../siteMonitor'
import SiteMonitorFields from './SiteMonitorFields.vue'

interface Props {
  site?: SiteInfo
  bulkSites?: Map<number, string>
}

interface Emits {
  (e: 'refresh'): void
}

const props = defineProps<Props>()
const emit = defineEmits<Emits>()
const { message, notification } = useGlobalApp()

const visible = defineModel<boolean>('open', { required: true })
const testing = ref(false)
const saving = ref(false)
const bulkEnabled = ref<boolean>()
const formLoaded = ref(false)
const externalNotifies = ref<ExternalNotify[]>([])
// Probe kinds plugins offer next to the built-in check
const probeKinds = ref<ProbeKindInfo[]>([])

const methodOptions: SelectProps['options'] = [
  { label: 'GET', value: 'GET' },
  { label: 'POST', value: 'POST' },
  { label: 'PUT', value: 'PUT' },
  { label: 'HEAD', value: 'HEAD' },
  { label: 'OPTIONS', value: 'OPTIONS' },
]

function formatNotifyLabel(notify: ExternalNotify): string {
  const description = notify.description?.trim()
  const suffix = description
    ? ` (${description})`
    : ''
  return `${notify.type} (#${notify.id})${suffix}`
}

const notificationOptions = computed<SelectProps['options']>(() => externalNotifies.value.map(notify => ({
  label: formatNotifyLabel(notify),
  value: notify.id,
})))

const formData = ref<EnhancedHealthCheckConfig>({
  // Basic settings
  enabled: true,
  interval: 300,
  timeout: 10,
  userAgent: 'Nginx-UI Enhanced Checker/2.0',
  maxRedirects: 3,
  followRedirects: true,
  checkFavicon: true,

  // Protocol settings
  protocol: 'http',
  method: 'GET',
  path: '/',
  headers: [],
  body: '',
  targetURL: '',
  clickURL: '',

  // Response validation
  expectedStatus: [200],
  expectedText: '',
  notExpectedText: '',
  validateSSL: false,
  verifyHostname: false,

  // gRPC settings
  grpcService: '',
  grpcMethod: 'Check',

  // Advanced settings
  dnsResolver: '',
  sourceIP: '',
  clientCert: '',
  clientKey: '',

  // Alert settings
  alertEnabled: false,
  alertStatusCodes: [502, 503, 504],
  alertNetworkErrors: true,
  alertFailureThreshold: 2,
  alertRecoveryEnabled: true,
  alertCooldownSeconds: 900,
  externalNotifyIds: [],

  // Plugin probe kind
  probeKind: '',
  probeConfig: {},
})

// Name and URL of a monitor added by hand; a site takes both from its
// configuration.
const monitor = ref<MonitorTarget>()
const deleting = ref(false)

// The URL of a monitor decides the protocol of its check.
watch(() => monitor.value?.url, url => {
  if (url && isMonitorURL(url))
    formData.value.protocol = monitorProtocol(url)
})

const usesProbeKind = computed(() => formData.value.probeKind !== '')

const selectedProbeKind = computed(() => probeKinds.value.find(kind => kind.kind === formData.value.probeKind))

// The selector only shows up when a plugin offers a kind, or when the site
// still uses one whose plugin is gone.
const probeKindOptions = computed<SelectProps['options']>(() => {
  const options = [
    {
      label: $gettext('Built-in HTTP / gRPC check'),
      value: '',
    },
    ...probeKinds.value.map(kind => ({
      label: translatePluginText(kind.name),
      value: kind.kind,
    })),
  ]
  if (usesProbeKind.value && !selectedProbeKind.value) {
    options.push({
      label: $gettext('%{kind} (unavailable)', { kind: formData.value.probeKind }),
      value: formData.value.probeKind,
    })
  }
  return options
})

function handleProbeKindChange() {
  formData.value.probeConfig = {}
}

interface StatusCodeOption {
  value: number
  label: string
}

function createStatusOption(code: number, description: string): StatusCodeOption {
  return {
    value: code,
    label: `${code} ${description}`,
  }
}

const statusCodeOptions = computed<SelectProps['options']>(() => [
  {
    label: $gettext('Informational Responses (1xx)'),
    options: [
      createStatusOption(100, 'Continue'),
      createStatusOption(101, 'Switching Protocols'),
      createStatusOption(102, 'Processing'),
      createStatusOption(103, 'Early Hints'),
    ],
  },
  {
    label: $gettext('Successful Responses (2xx)'),
    options: [
      createStatusOption(200, 'OK'),
      createStatusOption(201, 'Created'),
      createStatusOption(202, 'Accepted'),
      createStatusOption(203, 'Non-Authoritative Information'),
      createStatusOption(204, 'No Content'),
      createStatusOption(205, 'Reset Content'),
      createStatusOption(206, 'Partial Content'),
      createStatusOption(207, 'Multi-Status'),
      createStatusOption(208, 'Already Reported'),
      createStatusOption(226, 'IM Used'),
    ],
  },
  {
    label: $gettext('Redirection Messages (3xx)'),
    options: [
      createStatusOption(300, 'Multiple Choices'),
      createStatusOption(301, 'Moved Permanently'),
      createStatusOption(302, 'Found'),
      createStatusOption(303, 'See Other'),
      createStatusOption(304, 'Not Modified'),
      createStatusOption(305, 'Use Proxy'),
      createStatusOption(306, 'Switch Proxy (Unused)'),
      createStatusOption(307, 'Temporary Redirect'),
      createStatusOption(308, 'Permanent Redirect'),
    ],
  },
  {
    label: $gettext('Client Error Responses (4xx)'),
    options: [
      createStatusOption(400, 'Bad Request'),
      createStatusOption(401, 'Unauthorized'),
      createStatusOption(402, 'Payment Required'),
      createStatusOption(403, 'Forbidden'),
      createStatusOption(404, 'Not Found'),
      createStatusOption(405, 'Method Not Allowed'),
      createStatusOption(406, 'Not Acceptable'),
      createStatusOption(407, 'Proxy Authentication Required'),
      createStatusOption(408, 'Request Timeout'),
      createStatusOption(409, 'Conflict'),
      createStatusOption(410, 'Gone'),
      createStatusOption(411, 'Length Required'),
      createStatusOption(412, 'Precondition Failed'),
      createStatusOption(413, 'Payload Too Large'),
      createStatusOption(414, 'URI Too Long'),
      createStatusOption(415, 'Unsupported Media Type'),
      createStatusOption(416, 'Range Not Satisfiable'),
      createStatusOption(417, 'Expectation Failed'),
      createStatusOption(418, 'I\'m a teapot'),
      createStatusOption(421, 'Misdirected Request'),
      createStatusOption(422, 'Unprocessable Content'),
      createStatusOption(423, 'Locked'),
      createStatusOption(424, 'Failed Dependency'),
      createStatusOption(425, 'Too Early'),
      createStatusOption(426, 'Upgrade Required'),
      createStatusOption(428, 'Precondition Required'),
      createStatusOption(429, 'Too Many Requests'),
      createStatusOption(431, 'Request Header Fields Too Large'),
      createStatusOption(451, 'Unavailable For Legal Reasons'),
    ],
  },
  {
    label: $gettext('Server Error Responses (5xx)'),
    options: [
      createStatusOption(500, 'Internal Server Error'),
      createStatusOption(501, 'Not Implemented'),
      createStatusOption(502, 'Bad Gateway'),
      createStatusOption(503, 'Service Unavailable'),
      createStatusOption(504, 'Gateway Timeout'),
      createStatusOption(505, 'HTTP Version Not Supported'),
      createStatusOption(506, 'Variant Also Negotiates'),
      createStatusOption(507, 'Insufficient Storage'),
      createStatusOption(508, 'Loop Detected'),
      createStatusOption(510, 'Not Extended'),
      createStatusOption(511, 'Network Authentication Required'),
    ],
  },
])

watch(visible, async (open, _, onCleanup) => {
  if (!open)
    return

  let cancelled = false
  onCleanup(() => {
    cancelled = true
  })
  const site = props.site
  formLoaded.value = false
  monitor.value = site?.external
    ? { name: site.site_name || '', url: site.display_url || '' }
    : undefined
  if (props.bulkSites) {
    resetForm()
    bulkEnabled.value = undefined
    externalNotifies.value = []
  }

  try {
    const [config, notifyResponse, probeKindResponse] = await Promise.all([
      site && siteNavigationApi.getHealthCheck(site.id),
      listExternalNotifies(),
      site && siteNavigationApi.getProbeKinds().catch(() => ({ data: [] as ProbeKindInfo[] })),
    ])
    if (cancelled)
      return
    externalNotifies.value = (notifyResponse.data || []).filter(item => item.enabled)
    formLoaded.value = true
    if (!config)
      return
    probeKinds.value = probeKindResponse?.data || []

    // Convert backend config to frontend format
    formData.value = {
      // Basic settings
      enabled: config.health_check_enabled ?? true,
      interval: config.check_interval ?? 300,
      timeout: config.timeout ?? 10,
      userAgent: config.user_agent ?? 'Nginx-UI Enhanced Checker/2.0',
      maxRedirects: config.max_redirects ?? 3,
      followRedirects: config.follow_redirects ?? true,
      checkFavicon: config.check_favicon ?? true,

      // Protocol settings
      protocol: config.health_check_config?.protocol ?? 'http',
      method: config.health_check_config?.method ?? 'GET',
      path: config.health_check_config?.path ?? '/',
      headers: convertHeadersToArray(config.health_check_config?.headers ?? {}),
      body: config.health_check_config?.body ?? '',
      targetURL: config.health_check_config?.target_url ?? '',
      clickURL: config.health_check_config?.click_url ?? '',

      // Response validation
      expectedStatus: config.health_check_config?.expected_status ?? [200],
      expectedText: config.health_check_config?.expected_text ?? '',
      notExpectedText: config.health_check_config?.not_expected_text ?? '',
      validateSSL: config.health_check_config?.validate_ssl ?? false,
      verifyHostname: config.health_check_config?.verify_hostname ?? false,

      // gRPC settings
      grpcService: config.health_check_config?.grpc_service ?? '',
      grpcMethod: config.health_check_config?.grpc_method ?? 'Check',

      // Advanced settings
      dnsResolver: config.health_check_config?.dns_resolver ?? '',
      sourceIP: config.health_check_config?.source_ip ?? '',
      clientCert: config.health_check_config?.client_cert ?? '',
      clientKey: config.health_check_config?.client_key ?? '',

      // Alert settings
      alertEnabled: config.health_check_alert?.enabled ?? false,
      alertStatusCodes: config.health_check_alert?.status_codes ?? [502, 503, 504],
      alertNetworkErrors: config.health_check_alert?.network_errors ?? true,
      alertFailureThreshold: config.health_check_alert?.failure_threshold ?? 2,
      alertRecoveryEnabled: config.health_check_alert?.recovery_enabled ?? true,
      alertCooldownSeconds: config.health_check_alert?.cooldown_seconds ?? 900,
      externalNotifyIds: config.health_check_alert?.external_notify_ids ?? [],

      // Plugin probe kind
      probeKind: config.probe_kind ?? '',
      probeConfig: { ...config.probe_config },
    }
  }
  catch (error) {
    if (cancelled)
      return
    if (props.bulkSites) {
      message.error($gettext('Failed to load notification channels'))
      return
    }
    console.error('Failed to load health check config:', error)
    // Fallback to defaults
    resetForm()
  }
}, { immediate: true })

function resetForm() {
  formData.value = {
    // Basic settings
    enabled: true,
    interval: 300,
    timeout: 10,
    userAgent: 'Nginx-UI Enhanced Checker/2.0',
    maxRedirects: 3,
    followRedirects: true,
    checkFavicon: true,

    // Protocol settings
    protocol: 'http',
    method: 'GET',
    path: '/',
    headers: [],
    body: '',
    targetURL: '',
    clickURL: '',

    // Response validation
    expectedStatus: [200],
    expectedText: '',
    notExpectedText: '',
    validateSSL: false,
    verifyHostname: false,

    // gRPC settings
    grpcService: '',
    grpcMethod: 'Check',

    // Advanced settings
    dnsResolver: '',
    sourceIP: '',
    clientCert: '',
    clientKey: '',

    // Alert settings
    alertEnabled: false,
    alertStatusCodes: [502, 503, 504],
    alertNetworkErrors: true,
    alertFailureThreshold: 2,
    alertRecoveryEnabled: true,
    alertCooldownSeconds: 900,
    externalNotifyIds: [],

    // Plugin probe kind
    probeKind: '',
    probeConfig: {},
  }
}

function convertHeadersToArray(headers: { [key: string]: string }): HeaderItem[] {
  return Object.entries(headers || {}).map(([name, value]) => ({ name, value }))
}

function isHttpProtocol(protocol: string): boolean {
  return ['http', 'https'].includes(protocol)
}

function isGrpcProtocol(protocol: string): boolean {
  return ['grpc', 'grpcs'].includes(protocol)
}

function isDefaultHttpPort(port: string, protocol: string): boolean {
  return (port === '80' && protocol === 'http')
    || (port === '443' && protocol === 'https')
    || !port
}

function isDefaultGrpcPort(port: string, protocol: string): boolean {
  return (port === '80' && protocol === 'grpc')
    || (port === '443' && protocol === 'grpcs')
}

function getGrpcDefaultPort(urlProtocol: string, protocol: string): string {
  return (urlProtocol === 'https:' || protocol === 'grpcs')
    ? '443'
    : '80'
}

function buildUrl(protocol: string, hostname: string, port?: string): string {
  return port
    ? `${protocol}://${hostname}:${port}`
    : `${protocol}://${hostname}`
}

function getHttpTestUrl(protocol: string, siteUrl: string): string {
  try {
    const url = new URL(siteUrl)
    const hostname = url.hostname
    const port = url.port

    if (isDefaultHttpPort(port, protocol)) {
      return buildUrl(protocol, hostname)
    }
    return buildUrl(protocol, hostname, port)
  }
  catch {
    return `${protocol}://${siteUrl}`
  }
}

function getGrpcTestUrl(protocol: string, siteUrl: string): string {
  try {
    const url = new URL(siteUrl)
    const hostname = url.hostname
    let port = url.port

    if (!port) {
      port = getGrpcDefaultPort(url.protocol, protocol)
    }

    if (isDefaultGrpcPort(port, protocol)) {
      return buildUrl(protocol, hostname)
    }
    return buildUrl(protocol, hostname, port)
  }
  catch {
    return `${protocol}://${siteUrl}`
  }
}

function getTestUrl(): string {
  if (!props.site) {
    return ''
  }

  const protocol = formData.value.protocol

  if (isHttpProtocol(protocol)) {
    return getHttpTestUrl(protocol, props.site.display_url || props.site.url || '')
  }

  if (isGrpcProtocol(protocol)) {
    return getGrpcTestUrl(protocol, props.site.display_url || props.site.url || '')
  }

  return props.site.display_url || props.site.url || ''
}

function getSiteListDisplayName(): string {
  if (!props.site)
    return '-'

  const baseName = props.site.site_name || props.site.name || '-'
  if (Number.isFinite(props.site.index) && props.site.index > 0)
    return `${baseName} [${props.site.index}]`

  return baseName
}

function getServerNameDisplay(): string {
  if (!props.site)
    return '-'

  return props.site.name || '-'
}

function getModalTitle(): string {
  if (props.bulkSites)
    return $gettext('Failure notifications for all sites')
  return `${$gettext('Health Check Configuration')} - ${getSiteListDisplayName()}`
}

function addHeader() {
  formData.value.headers.push({ name: '', value: '' })
}

function removeHeader(index: number) {
  formData.value.headers.splice(index, 1)
}

function handleCancel() {
  visible.value = false
}

function getAlertSettings(enabled: boolean) {
  const config = formData.value
  return {
    enabled,
    status_codes: config.alertStatusCodes,
    network_errors: config.alertNetworkErrors,
    failure_threshold: config.alertFailureThreshold,
    recovery_enabled: config.alertRecoveryEnabled,
    cooldown_seconds: config.alertCooldownSeconds,
    external_notify_ids: config.externalNotifyIds,
  }
}

const canSave = computed(() => {
  if (!props.bulkSites)
    return formLoaded.value && (!monitor.value || isMonitorURL(monitor.value.url))
  return props.bulkSites.size > 0 && bulkEnabled.value !== undefined && (!bulkEnabled.value || formLoaded.value)
})

async function saveBulkAlerts(sites: Map<number, string>, enabled: boolean) {
  const result = await applyBulkSiteAlerts(siteNavigationApi, sites.keys(), getAlertSettings(enabled))
  if (result.cancelled) {
    if (result.hasSaved)
      emit('refresh')
    return false
  }

  const { failedIds, syncWarnings } = result
  const siteLabel = (id: number) => `${sites.get(id)} (#${id})`
  if (failedIds.length) {
    notification.error({
      title: $gettext('Could not update notifications for these sites'),
      description: failedIds.map(siteLabel).join(', '),
      duration: 0,
    })
  }
  if (syncWarnings.length) {
    notification.warning({
      title: $gettext('Saved locally, but some nodes failed to synchronize'),
      description: syncWarnings.map(({ id, node }) => `${siteLabel(id)} (${node})`).join(', '),
      duration: 0,
    })
  }
  if (!failedIds.length && !syncWarnings.length)
    message.success($gettext('Failure notification settings applied to all sites'))
  return true
}

async function handleSave() {
  if (saving.value || !canSave.value)
    return

  saving.value = true
  try {
    if (props.bulkSites && bulkEnabled.value !== undefined) {
      const completed = await saveBulkAlerts(props.bulkSites, bulkEnabled.value)
      if (!completed)
        return
    }
    else {
      await saveSite()
    }
    emit('refresh')
    visible.value = false
  }
  catch (error) {
    console.error('Failed to save health check config:', error)
    message.error($gettext('Failed to save health check configuration'))
  }
  finally {
    saving.value = false
  }
}

async function saveSite() {
  if (!props.site)
    return

  // Convert headers array to map for backend
  const config = { ...formData.value }
  const headersMap: { [key: string]: string } = {}
  config.headers.forEach(header => {
    if (header.name && header.value) {
      headersMap[header.name] = header.value
    }
  })

  // Create the config object for the backend
  const backendConfig = {
    url: props.site.url,
    health_check_enabled: config.enabled,
    check_interval: config.interval,
    timeout: config.timeout,
    user_agent: config.userAgent,
    max_redirects: config.maxRedirects,
    follow_redirects: config.followRedirects,
    check_favicon: config.checkFavicon,

    // Enhanced health check config
    health_check_config: {
      protocol: config.protocol,
      method: config.method,
      path: config.path,
      headers: headersMap,
      body: config.body,
      expected_status: config.expectedStatus,
      expected_text: config.expectedText,
      not_expected_text: config.notExpectedText,
      validate_ssl: config.validateSSL,
      grpc_service: config.grpcService,
      grpc_method: config.grpcMethod,
      dns_resolver: config.dnsResolver,
      source_ip: config.sourceIP,
      verify_hostname: config.verifyHostname,
      client_cert: config.clientCert,
      client_key: config.clientKey,
      target_url: config.targetURL,
      click_url: config.clickURL,
    },
    health_check_alert: getAlertSettings(config.alertEnabled),
    probe_kind: config.probeKind || undefined,
    probe_config: config.probeKind ? config.probeConfig : undefined,
    monitor: monitor.value,
  }

  const response = await siteNavigationApi.updateHealthCheck(props.site.id, backendConfig)
  message.success($gettext('Health check configuration saved successfully'))
  const failedNodes = (response.sync_results || []).filter(result => !result.success)
  if (failedNodes.length > 0) {
    message.warning($gettext('Saved locally, but failed to synchronize %{count} node(s)', {
      count: String(failedNodes.length),
    }))
  }
}

async function handleDelete() {
  if (!props.site)
    return

  deleting.value = true
  try {
    await siteNavigationApi.deleteMonitor(props.site.id)
    message.success($gettext('Monitor deleted'))
    emit('refresh')
    visible.value = false
  }
  catch (error) {
    console.error('Failed to delete monitor:', error)
  }
  finally {
    deleting.value = false
  }
}

async function handleTest() {
  if (!props.site)
    return

  try {
    testing.value = true

    // Create a test configuration
    const testConfig = {
      protocol: formData.value.protocol,
      method: formData.value.method,
      path: formData.value.path,
      headers: formData.value.headers.reduce((acc, header) => {
        if (header.name && header.value) {
          acc[header.name] = header.value
        }
        return acc
      }, {} as { [key: string]: string }),
      body: formData.value.body,
      expected_status: formData.value.expectedStatus,
      expected_text: formData.value.expectedText,
      not_expected_text: formData.value.notExpectedText,
      validate_ssl: formData.value.validateSSL,
      grpc_service: formData.value.grpcService,
      grpc_method: formData.value.grpcMethod,
      timeout: formData.value.timeout,
      // Test the URL in the form, which may not be saved yet.
      target_url: formData.value.targetURL || monitor.value?.url.trim() || '',
    }

    // Call test API endpoint (we'll need to create this)
    const result = await siteNavigationApi.testHealthCheck(props.site.id, testConfig, usesProbeKind.value
      ? { probe_kind: formData.value.probeKind, probe_config: formData.value.probeConfig }
      : {})

    if (result.success) {
      message.success($gettext('Test successful! Response time: %{response_time}ms', {
        response_time: String(result.response_time || 0),
      }))
    }
    else {
      message.error($gettext('Test failed: %{error}', { error: result.error || 'Unknown error' }))
    }
  }
  catch (error) {
    console.error('Health check test failed:', error)
    message.error($gettext('Test failed: Unable to perform health check'))
  }
  finally {
    testing.value = false
  }
}
</script>

<template>
  <AModal
    v-model:open="visible" :title="getModalTitle()"
    :closable="!saving" :mask-closable="!saving" :keyboard="!saving"
    width="800px" @cancel="handleCancel"
  >
    <div>
      <AAlert
        v-if="bulkSites"
        class="mb-4"
        type="info"
        show-icon
        :title="$ngettext('Apply once to %{count} dashboard site', 'Apply once to %{count} dashboard sites', bulkSites.size, { count: String(bulkSites.size) })"
        :description="$gettext('Enabling replaces the alert rules and channels for each site. Disabling keeps each site’s rules and channels. Health checks and future sites are unaffected.')"
      />
      <div v-else-if="!monitor" class="mb-4 rounded-md bg-gray-50 p-3 text-sm text-gray-600 dark:bg-gray-800 dark:text-gray-300">
        <div>
          <span class="font-medium">{{ $gettext('Server Name') }}:</span>
          <span class="ml-1">{{ getServerNameDisplay() }}</span>
        </div>
      </div>

      <AForm :model="formData" :disabled="saving" layout="vertical" :label-col="{ span: 24 }" :wrapper-col="{ span: 24 }">
        <div v-if="!bulkSites">
          <SiteMonitorFields v-if="monitor" v-model="monitor" />

          <!-- Enable/Disable Health Check -->
          <AFormItem :label="$gettext('Enable Health Check')">
            <div class="flex items-center gap-2">
              <ASwitch v-model:checked="formData.enabled" data-testid="site-health-check-enabled" />
              <span class="text-sm text-gray-500 dark:text-gray-400">
                {{ formData.enabled ? $gettext('Health check is enabled') : $gettext('Health check is disabled') }}
              </span>
            </div>
          </AFormItem>

          <ADivider />

          <!-- Check method, shown when a plugin offers a probe kind -->
          <AFormItem
            v-if="probeKindOptions && probeKindOptions.length > 1"
            :label="$gettext('Check Method')"
          >
            <ASelect
              v-model:value="formData.probeKind"
              data-testid="health-check-probe-kind"
              :options="probeKindOptions"
              @change="handleProbeKindChange"
            />
          </AFormItem>

          <template v-if="usesProbeKind">
            <AAlert
              v-if="!selectedProbeKind"
              type="warning"
              show-icon
              class="mb-4"
              :title="$gettext('The plugin that provides this check is not enabled. The site is reported as an error until it is enabled again or another check method is selected.')"
            />
            <PluginConfigForm
              v-else
              v-model="formData.probeConfig"
              :fields="selectedProbeKind.fields"
            />
          </template>

          <!-- Protocol Selection -->
          <AFormItem v-if="!usesProbeKind && !monitor" :label="$gettext('Protocol')">
            <ARadioGroup v-model:value="formData.protocol">
              <ARadio value="http">
                HTTP
              </ARadio>
              <ARadio value="https">
                HTTPS
              </ARadio>
              <ARadio value="grpc">
                gRPC
              </ARadio>
              <ARadio value="grpcs">
                gRPCS
              </ARadio>
            </ARadioGroup>
          </AFormItem>

          <AFormItem
            v-if="!monitor || formData.targetURL"
            :label="$gettext('Custom Health Check Target')"
            :help="$gettext('Optional absolute URL. Use it when the public address differs from the actual upstream host or port.')"
          >
            <AInput
              v-model:value="formData.targetURL"
              data-testid="health-check-target-url"
              :placeholder="getTestUrl() || 'https://127.0.0.1:8443'"
            />
          </AFormItem>

          <AFormItem
            :label="$gettext('Site Card Click URL')"
            :help="$gettext('Optional absolute HTTP/HTTPS URL used when opening this site card. If empty, the default site URL is used.')"
          >
            <AInput
              v-model:value="formData.clickURL"
              data-testid="site-card-click-url"
              :placeholder="props.site?.display_url || props.site?.url || 'https://127.0.0.1:8443'"
            />
          </AFormItem>

          <!-- HTTP/HTTPS Settings -->
          <div v-if="!usesProbeKind && !['grpc', 'grpcs'].includes(formData.protocol)">
            <ARow :gutter="16">
              <ACol :span="12">
                <AFormItem :label="$gettext('HTTP Method')">
                  <ASelect v-model:value="formData.method" style="width: 100%" :options="methodOptions" />
                </AFormItem>
              </ACol>
              <ACol :span="12">
                <AFormItem v-if="!monitor" :label="$gettext('Path')">
                  <AInput v-model:value="formData.path" placeholder="/" />
                </AFormItem>
              </ACol>
            </ARow>

            <AFormItem :label="$gettext('Custom Headers')" class="mb-4">
              <div class="space-y-2">
                <div v-for="(header, index) in formData.headers" :key="index" class="flex gap-2">
                  <AInput v-model:value="header.name" placeholder="Header Name" class="flex-1" />
                  <AInput v-model:value="header.value" placeholder="Header Value" class="flex-1" />
                  <AButton type="text" danger @click="removeHeader(index)">
                    <template #icon>
                      <CloseOutlined />
                    </template>
                  </AButton>
                </div>
                <AButton type="dashed" class="w-full" @click="addHeader">
                  <template #icon>
                    <PlusOutlined />
                  </template>
                  {{ $gettext('Add Header') }}
                </AButton>
              </div>
            </AFormItem>

            <AFormItem v-if="formData.method !== 'GET'" :label="$gettext('Request Body')">
              <ATextarea v-model:value="formData.body" :rows="3" />
            </AFormItem>

            <AFormItem :label="$gettext('Expected Status Codes')">
              <ASelect
                v-model:value="formData.expectedStatus"
                mode="multiple"
                style="width: 100%"
                placeholder="200, 201, 204..."
                :options="statusCodeOptions"
              />
            </AFormItem>

            <ARow :gutter="16">
              <ACol :span="12">
                <AFormItem :label="$gettext('Expected Text')">
                  <AInput v-model:value="formData.expectedText" placeholder="Success" />
                </AFormItem>
              </ACol>
              <ACol :span="12">
                <AFormItem :label="$gettext('Not Expected Text')">
                  <AInput v-model:value="formData.notExpectedText" placeholder="Error" />
                </AFormItem>
              </ACol>
            </ARow>
          </div>

          <!-- gRPC/gRPCS Settings -->
          <div v-if="!usesProbeKind && ['grpc', 'grpcs'].includes(formData.protocol)">
            <AAlert
              v-if="['grpc', 'grpcs'].includes(formData.protocol)"
              :title="formData.protocol === 'grpcs'
                ? $gettext('gRPCS uses TLS encryption. Server must implement gRPC Health Check service. For testing, SSL validation is disabled by default.')
                : $gettext('gRPC health check requires server to implement gRPC Health Check service (grpc.health.v1.Health).')" type="info" show-icon class="mb-4"
            />
            <AAlert
              :title="$gettext('Note: If the server does not support gRPC Reflection, health checks may fail. Please ensure your gRPC server has Reflection enabled.')"
              type="warning" show-icon class="mb-4"
            />
            <ARow :gutter="16">
              <ACol :span="12">
                <AFormItem :label="$gettext('Service Name')">
                  <AInput v-model:value="formData.grpcService" placeholder="my.service.v1.MyService" />
                </AFormItem>
              </ACol>
              <ACol :span="12">
                <AFormItem :label="$gettext('Method Name')">
                  <AInput v-model:value="formData.grpcMethod" placeholder="Check" />
                </AFormItem>
              </ACol>
            </ARow>
          </div>

          <!-- Advanced Settings -->
          <ACollapse :items="[{ key: 'advanced', label: $gettext('Advanced Settings') }]">
            <template #contentRender>
              <ARow :gutter="16">
                <ACol :span="12">
                  <AFormItem :label="$gettext('Check Interval (seconds)')">
                    <AInputNumber v-model:value="formData.interval" :min="30" :max="3600" style="width: 100%" />
                  </AFormItem>
                </ACol>
                <ACol :span="12">
                  <AFormItem :label="$gettext('Timeout (seconds)')">
                    <AInputNumber v-model:value="formData.timeout" :min="5" :max="60" style="width: 100%" />
                  </AFormItem>
                </ACol>
              </ARow>

              <AFormItem v-if="!usesProbeKind" :label="$gettext('User Agent')">
                <AInput v-model:value="formData.userAgent" />
              </AFormItem>

              <div v-if="!usesProbeKind && !['grpc', 'grpcs'].includes(formData.protocol)">
                <ARow :gutter="16">
                  <ACol :span="12">
                    <AFormItem :label="$gettext('Max Redirects')">
                      <AInputNumber v-model:value="formData.maxRedirects" :min="0" :max="10" style="width: 100%" />
                    </AFormItem>
                  </ACol>
                  <ACol :span="12">
                    <AFormItem>
                      <ACheckbox v-model:checked="formData.followRedirects">
                        {{ $gettext('Follow Redirects') }}
                      </ACheckbox>
                    </AFormItem>
                  </ACol>
                </ARow>

                <AFormItem>
                  <ACheckbox v-model:checked="formData.validateSSL">
                    {{ $gettext('Validate SSL Certificate') }}
                  </ACheckbox>
                </AFormItem>

                <AFormItem>
                  <ACheckbox v-model:checked="formData.verifyHostname">
                    {{ $gettext('Verify Hostname') }}
                  </ACheckbox>
                </AFormItem>

                <AFormItem>
                  <ACheckbox v-model:checked="formData.checkFavicon">
                    {{ $gettext('Check Favicon') }}
                  </ACheckbox>
                </AFormItem>
              </div>

              <!-- DNS & Network -->
              <ARow v-if="!usesProbeKind" :gutter="16">
                <ACol :span="12">
                  <AFormItem :label="$gettext('DNS Resolver')">
                    <AInput v-model:value="formData.dnsResolver" placeholder="8.8.8.8:53" />
                  </AFormItem>
                </ACol>
                <ACol :span="12">
                  <AFormItem :label="$gettext('Source IP')">
                    <AInput v-model:value="formData.sourceIP" placeholder="192.168.1.100" />
                  </AFormItem>
                </ACol>
              </ARow>

              <!-- Client Certificates -->
              <ARow v-if="!usesProbeKind" :gutter="16">
                <ACol :span="12">
                  <AFormItem :label="$gettext('Client Certificate')">
                    <AInput v-model:value="formData.clientCert" placeholder="/path/to/client.crt" />
                  </AFormItem>
                </ACol>
                <ACol :span="12">
                  <AFormItem :label="$gettext('Client Key')">
                    <AInput v-model:value="formData.clientKey" placeholder="/path/to/client.key" />
                  </AFormItem>
                </ACol>
              </ARow>
            </template>
          </ACollapse>

          <ADivider />
        </div>
        <div>
          <section data-testid="health-check-alert-settings">
            <AFormItem :label="$gettext('Failure Notifications')">
              <ARadioGroup v-if="bulkSites" v-model:value="bulkEnabled">
                <ARadio :value="true">
                  {{ $gettext('Enable') }}
                </ARadio>
                <ARadio :value="false">
                  {{ $gettext('Disable') }}
                </ARadio>
              </ARadioGroup>
              <div v-else class="flex items-center gap-2">
                <ASwitch v-model:checked="formData.alertEnabled" data-testid="health-alert-enabled" />
                <span class="text-sm text-gray-500 dark:text-gray-400">
                  {{ formData.alertEnabled ? $gettext('Notifications are enabled') : $gettext('Notifications are disabled') }}
                </span>
              </div>
            </AFormItem>

            <template v-if="bulkSites ? bulkEnabled : formData.alertEnabled">
              <AFormItem :label="$gettext('Failure Status Codes')">
                <ASelect
                  v-model:value="formData.alertStatusCodes"
                  data-testid="health-alert-status-codes"
                  mode="multiple"
                  style="width: 100%"
                  :placeholder="$gettext('Select status codes')"
                  :options="statusCodeOptions"
                />
              </AFormItem>

              <AFormItem>
                <ACheckbox v-model:checked="formData.alertNetworkErrors" data-testid="health-alert-network-errors">
                  {{ $gettext('Notify on connection, DNS, and timeout errors') }}
                </ACheckbox>
              </AFormItem>

              <ARow :gutter="16">
                <ACol :span="12">
                  <AFormItem :label="$gettext('Consecutive Failures')">
                    <AInputNumber
                      v-model:value="formData.alertFailureThreshold"
                      data-testid="health-alert-failure-threshold"
                      :min="1"
                      :max="100"
                      style="width: 100%"
                    />
                  </AFormItem>
                </ACol>
                <ACol :span="12">
                  <AFormItem :label="$gettext('Reminder Cooldown (seconds)')">
                    <AInputNumber
                      v-model:value="formData.alertCooldownSeconds"
                      data-testid="health-alert-cooldown"
                      :min="0"
                      :max="86400"
                      style="width: 100%"
                    />
                  </AFormItem>
                </ACol>
              </ARow>

              <AFormItem>
                <ACheckbox v-model:checked="formData.alertRecoveryEnabled" data-testid="health-alert-recovery">
                  {{ $gettext('Notify when the site recovers') }}
                </ACheckbox>
              </AFormItem>

              <AFormItem :label="$gettext('Notification Channels')">
                <ASelect
                  v-model:value="formData.externalNotifyIds"
                  data-testid="health-alert-notifiers"
                  mode="multiple"
                  style="width: 100%"
                  :placeholder="$gettext('Select notification channels')"
                  :options="notificationOptions"
                />
              </AFormItem>
            </template>
          </section>
        </div>
      </AForm>
    </div>

    <template #footer>
      <APopconfirm
        v-if="monitor"
        :title="$gettext('Delete this monitor and its alert settings?')"
        :ok-text="$gettext('Delete')"
        :cancel-text="$gettext('Cancel')"
        @confirm="handleDelete"
      >
        <AButton danger :loading="deleting" :disabled="saving" data-testid="delete-site-monitor">
          {{ $gettext('Delete') }}
        </AButton>
      </APopconfirm>
      <AButton :disabled="saving" @click="handleCancel">
        {{ $gettext('Cancel') }}
      </AButton>
      <AButton type="primary" :loading="saving" :disabled="!canSave" @click="handleSave">
        {{ $gettext('Save') }}
      </AButton>
      <AButton v-if="!bulkSites" :loading="testing" @click="handleTest">
        {{ $gettext('Test') }}
      </AButton>
    </template>
  </AModal>
</template>

<style scoped>
  .grpc-help-content {
    font-size: 14px;
    line-height: 1.6;
  }

  .grpc-help-content h4 {
    color: #1890ff;
    margin: 16px 0 8px 0;
    font-size: 16px;
    font-weight: 600;
  }

  .grpc-help-content h5 {
    color: #595959;
    margin: 12px 0 4px 0;
    font-size: 14px;
    font-weight: 500;
  }

  .grpc-help-content p {
    margin: 8px 0;
    color: #595959;
  }

  .code-examples {
    margin: 16px 0;
  }

  .code-examples pre {
    background-color: #f6f8fa;
    border: 1px solid #e1e4e8;
    border-radius: 6px;
    padding: 12px;
    margin: 8px 0;
    overflow-x: auto;
    font-family: 'SFMono-Regular', Consolas, 'Liberation Mono', Menlo, monospace;
    font-size: 13px;
    line-height: 1.4;
  }

  .code-examples code {
    color: #24292e;
    background: transparent;
    border: none;
    padding: 0;
  }

  .dark .code-examples pre {
    background-color: #161b22;
    border-color: #30363d;
  }

  .dark .code-examples code {
    color: #e6edf3;
  }

  .dark .grpc-help-content h4 {
    color: #58a6ff;
  }

  .dark .grpc-help-content h5,
  .dark .grpc-help-content p {
    color: #c9d1d9;
  }
</style>
