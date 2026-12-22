<script setup lang="ts">
import type { TableColumnsType } from 'antdv-next'
import type { UpstreamServerStats, UpstreamStats } from '@/api/nginx_log'
import { ReloadOutlined } from '@antdv-next/icons'
import nginxLog from '@/api/nginx_log'
import { bytesToSize } from '@/lib/helper'
import CodeBlock from '@/views/preference/components/NginxHostSetup/CodeBlock.vue'
import { formatErrorRate, formatResponseTime } from './trafficFormat'

const stats = shallowRef<UpstreamStats>()
const isLoading = ref(false)
const logPath = ref('')
const hours = ref(24)

const rangeOptions = computed(() => [
  {
    label: $gettext('1 hour'),
    value: 1,
  },
  {
    label: $gettext('1 day'),
    value: 24,
  },
  {
    label: $gettext('7 days'),
    value: 7 * 24,
  },
  {
    label: $gettext('30 days'),
    value: 30 * 24,
  },
])

const logOptions = computed(() => [
  {
    label: $gettext('All access logs'),
    value: '',
  },
  ...(stats.value?.logs ?? []).map(({ path }) => ({
    label: path,
    value: path,
  })),
])

// The logs the choice covers that have nothing to say about upstream servers.
const silentLogs = computed(() => (stats.value?.logs ?? [])
  .filter(log => !log.records_upstream && (!logPath.value || log.path === logPath.value)))

const columns = computed<TableColumnsType<UpstreamServerStats>>(() => [
  {
    title: $gettext('Server'),
    dataIndex: 'address',
    key: 'address',
    sorter: (a, b) => a.address.localeCompare(b.address),
  },
  {
    title: $gettext('Requests'),
    dataIndex: 'requests',
    key: 'requests',
    align: 'right',
    defaultSortOrder: 'descend',
    sorter: (a, b) => a.requests - b.requests,
    render: value => value.toLocaleString(),
  },
  {
    title: $gettext('5xx Errors'),
    dataIndex: 'server_errors',
    key: 'server_errors',
    align: 'right',
    sorter: (a, b) => a.server_errors - b.server_errors,
  },
  {
    title: $gettext('4xx Errors'),
    dataIndex: 'client_errors',
    key: 'client_errors',
    align: 'right',
    sorter: (a, b) => a.client_errors - b.client_errors,
    render: (value, record) => `${value.toLocaleString()} (${formatErrorRate(value, record.requests)})`,
  },
  {
    title: $gettext('Traffic'),
    dataIndex: 'bytes',
    key: 'bytes',
    align: 'right',
    width: 130,
    sorter: (a, b) => a.bytes - b.bytes,
    render: value => bytesToSize(value),
  },
  {
    title: $gettext('Average Response Time'),
    dataIndex: 'avg_response_time',
    key: 'avg_response_time',
    align: 'right',
    sorter: (a, b) => (a.avg_response_time ?? -1) - (b.avg_response_time ?? -1),
    render: value => formatResponseTime(value),
  },
  {
    title: $gettext('Longest Response Time'),
    dataIndex: 'max_response_time',
    key: 'max_response_time',
    align: 'right',
    sorter: (a, b) => (a.max_response_time ?? -1) - (b.max_response_time ?? -1),
    render: value => formatResponseTime(value),
  },
])

async function loadData() {
  const chosen = `${logPath.value}\n${hours.value}`
  isLoading.value = true
  try {
    const result = await nginxLog.getUpstreamStats({
      log_path: logPath.value || undefined,
      start_time: Math.floor(Date.now() / 1000) - hours.value * 3600,
    })
    // Another log or range may have been chosen in the meantime.
    if (chosen === `${logPath.value}\n${hours.value}`)
      stats.value = result
  }
  finally {
    if (chosen === `${logPath.value}\n${hours.value}`)
      isLoading.value = false
  }
}

watch([logPath, hours], loadData)
onMounted(loadData)
</script>

<template>
  <ACard :title="$gettext('Upstream Traffic')">
    <template #extra>
      <AButton :loading="isLoading" :aria-label="$gettext('Reload')" @click="loadData">
        <template #icon>
          <ReloadOutlined />
        </template>
      </AButton>
    </template>

    <AAlert
      v-if="stats && !stats.indexing_enabled"
      type="info"
      show-icon
      :title="$gettext('Log indexing is turned off')"
      :description="$gettext('The figures come from the indexed access logs. Enable advanced indexing in the log list first.')"
    >
      <template #action>
        <RouterLink to="/nginx_log/list">
          <AButton size="small">
            {{ $gettext('Open log list') }}
          </AButton>
        </RouterLink>
      </template>
    </AAlert>

    <template v-else>
      <AFlex wrap gap="small" class="mb-4">
        <ASelect
          v-model:value="logPath"
          class="w-full md:w-100"
          :options="logOptions"
          :aria-label="$gettext('Access log')"
        />
        <ASegmented
          v-model:value="hours"
          :options="rangeOptions"
          :aria-label="$gettext('Time range')"
        />
      </AFlex>

      <ACollapse
        v-if="stats && silentLogs.length"
        class="mb-4"
        data-testid="upstream-log-format"
        :default-active-key="stats.servers.length ? [] : ['format']"
        :items="[{ key: 'format', label: $gettext('Logs that do not record upstream servers: %{count}', { count: String(silentLogs.length) }) }]"
      >
        <template #contentRender>
          <p>
            {{ $gettext('The default log format does not say which server answered a request. Add this format to the http block of nginx.conf:') }}
          </p>
          <CodeBlock :code="stats.log_format" title="nginx.conf" />
          <p class="mt-4">
            {{ $gettext('Then name it in the access_log directives of the sites, for example:') }}
          </p>
          <CodeBlock :code="`access_log ${silentLogs[0].path} ${stats.log_format_name};`" :title="$gettext('Site')" />
          <p class="mt-4">
            {{ $gettext('Formats of your own that contain $upstream_addr are recognized as well. Only requests logged after the change are counted.') }}
          </p>
          <ul class="mb-0 pl-4">
            <li v-for="log in silentLogs" :key="log.path" class="break-all">
              {{ log.path }}
            </li>
          </ul>
        </template>
      </ACollapse>

      <ATable
        :columns="columns"
        :data-source="stats?.servers ?? []"
        :loading="isLoading"
        :pagination="{ hideOnSinglePage: true, showSizeChanger: false, pageSize: 50 }"
        :scroll="{ x: 1000 }"
        row-key="address"
      >
        <template #bodyCell="{ column, record }">
          <template v-if="column.key === 'server_errors'">
            <span :class="{ 'text-red-600 dark:text-red-400': record.server_errors > 0 }">
              {{ record.server_errors.toLocaleString() }} ({{ formatErrorRate(record.server_errors, record.requests) }})
            </span>
          </template>
        </template>
      </ATable>

      <ATypographyText type="secondary" class="block mt-4">
        {{ $gettext('A request that nginx passed on to another server counts for every server it tried. Servers that could not be reached count as 502, and those that did not answer in time as 504.') }}
      </ATypographyText>
    </template>
  </ACard>
</template>
