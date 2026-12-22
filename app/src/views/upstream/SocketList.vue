<script setup lang="ts">
import type { TableColumnsType } from 'antdv-next'
import type { ProbeKindInfo } from '@/api/site_navigation'
import type { SocketInfo, UpstreamStatus } from '@/api/upstream'
import { ReloadOutlined } from '@antdv-next/icons'
import { message, Tag, Tooltip } from 'antdv-next'
import { siteNavigationApi } from '@/api/site_navigation'
import upstream from '@/api/upstream'
import { useProxyAvailability } from '@/composables/useProxyAvailability'
import { useReadOnly } from '@/composables/useReadOnly'
import { formatDateTime } from '@/lib/helper'
import { probeKindLabel } from '@/plugin/probeKind'
import SocketProbeModal from './components/SocketProbeModal.vue'
import UpstreamDiscoveries from './components/UpstreamDiscoveries.vue'

const { isReadOnly } = useReadOnly()

const dataSource = ref<SocketInfo[]>([])
const loading = ref(false)
const globalHealthCheckEnabled = ref(true)
// Ways of checking a server that plugins offer next to the built-in connect
const probeKinds = ref<ProbeKindInfo[]>([])
const probeTarget = ref<SocketInfo>()
const probeModalVisible = ref(false)

// Subscribe to the shared availability socket for this page's lifetime. The
// connection is reference counted, so it is only closed once no other page
// needs it either.
const proxyAvailabilityStore = useProxyAvailability()

// The column only shows up when there is a choice to make, or one was made.
const hasProbeColumn = computed(() => probeKinds.value.length > 0 || dataSource.value.some(socket => socket.probe_kind))

const columns = computed<TableColumnsType<SocketInfo>>(() => [
  {
    title: () => $gettext('Socket'),
    dataIndex: 'socket',
    key: 'socket',
    width: 200,
  },
  {
    title: () => $gettext('Upstream'),
    dataIndex: 'upstream_name',
    key: 'upstream_name',
    width: 150,
    render: (_value, record) => {
      if (!record.upstream_name) {
        return $gettext('Direct')
      }
      return record.upstream_name
    },
  },
  {
    title: () => $gettext('Health Status'),
    key: 'status',
    width: 180,
    render: (_value, record) => {
      if (!globalHealthCheckEnabled.value) {
        return h(Tag, { color: 'warning', variant: 'filled' }, () => $gettext('Paused'))
      }
      if (!record.status) {
        return $gettext('No Data')
      }
      const status = record.status
      return h(Tooltip, { title: status.message }, () => h('div', { class: 'flex items-center' }, [
        h(Tag, {
          ...socketStatusTag(status),
          class: 'mr-2',
        }, () => socketStatusText(status)),
        status.online
          ? h('span', `${status.latency.toFixed(2)}ms`)
          : null,
      ]))
    },
  },
  {
    title: () => $gettext('Last Check'),
    dataIndex: 'last_check',
    key: 'last_check',
    width: 180,
    render: value => {
      return value
        ? formatDateTime(value)
        : '-'
    },
  },
  ...(hasProbeColumn.value
    ? [
        {
          title: () => $gettext('Check Method'),
          key: 'probe_kind',
          width: 200,
        },
      ]
    : []),
  {
    title: () => $gettext('Health Check'),
    key: 'enabled',
    width: 50,
    fixed: 'right',
  },
])

function socketStatusTag(status: UpstreamStatus) {
  if (status.check_failed)
    return { color: 'warning' }
  return {
    color: status.online ? 'success' : 'error',
  }
}

function socketStatusText(status: UpstreamStatus): string {
  if (status.check_failed)
    return $gettext('Check failed')
  return status.online
    ? $gettext('Online')
    : $gettext('Offline')
}

function openProbeSettings(socket: SocketInfo) {
  probeTarget.value = socket
  probeModalVisible.value = true
}

// Merge socket list with real-time availability data
function mergeSocketData(sockets: SocketInfo[]): SocketInfo[] {
  return sockets.map(socket => {
    // Get real-time status from availability store
    const availabilityResult = proxyAvailabilityStore.availabilityResults[socket.socket]

    if (availabilityResult) {
      return {
        ...socket,
        status: { ...availabilityResult },
        last_check: new Date().toISOString(),
      }
    }

    return socket
  })
}

// Computed data source that combines socket list with real-time availability
const enrichedDataSource = computed(() => {
  return mergeSocketData(dataSource.value)
})

async function loadData() {
  loading.value = true
  try {
    const res = await upstream.getSocketList()
    dataSource.value = res.data
    globalHealthCheckEnabled.value = res.global_health_check_enabled
  }
  catch {
    message.error('Failed to load socket data')
  }
  finally {
    loading.value = false
  }
}

async function handleToggleEnabled(socket: string, enabled: boolean | string | number) {
  const isEnabled = typeof enabled === 'boolean'
    ? enabled
    : Boolean(enabled)
  try {
    await upstream.updateSocketConfig(socket, { enabled: isEnabled })
    message.success(`Health check ${isEnabled ? 'enabled' : 'disabled'} for ${socket}`)
    await loadData()
  }
  catch {
    message.error('Failed to update socket configuration')
  }
}

async function loadProbeKinds() {
  try {
    probeKinds.value = (await siteNavigationApi.getProbeKinds()).data
  }
  catch {
    // Without the list every server keeps the check it has.
    probeKinds.value = []
  }
}

onMounted(() => Promise.all([
  loadData(),
  loadProbeKinds(),
]))
</script>

<template>
  <div>
    <ACard :title="$gettext('Upstream Sockets')">
      <template #extra>
        <AButton :loading @click="loadData">
          <template #icon>
            <ReloadOutlined />
          </template>
        </AButton>
      </template>

      <AAlert
        v-if="!globalHealthCheckEnabled"
        data-testid="upstream-health-check-global-paused"
        class="mb-4"
        type="warning"
        show-icon
        :title="$gettext('Upstream health checks are globally paused')"
        :description="$gettext('Per-target selections are preserved. Resume probes from Health Check preferences.')"
      />

      <ATable
        :columns="columns"
        :data-source="enrichedDataSource"
        :loading="loading"
        :pagination="false"
        :scroll="{ x: 1400 }"
        row-key="socket"
      >
        <template #bodyCell="{ column, record }">
          <template v-if="column.key === 'socket'">
            <ATag color="default" variant="filled" class="socket-tag">
              <template #icon>
                <span v-if="record.type === 'upstream'" class="target-type-icon">U</span>
                <span v-else class="target-type-icon">P</span>
              </template>
              {{ record.socket }}
            </ATag>
          </template>
          <template v-if="column.key === 'probe_kind'">
            <span v-if="record.is_consul || isReadOnly">
              {{ probeKindLabel(probeKinds, record.is_consul ? '' : record.probe_kind, $gettext('Built-in')) }}
            </span>
            <AButton
              v-else
              type="link"
              size="small"
              class="px-0"
              :data-testid="`upstream-probe-${record.socket}`"
              @click="openProbeSettings(record)"
            >
              {{ probeKindLabel(probeKinds, record.probe_kind, $gettext('Built-in')) }}
            </AButton>
          </template>
          <template v-if="column.key === 'enabled'">
            <ASwitch
              v-model:checked="record.enabled"
              :disabled="isReadOnly"
              :data-testid="`upstream-health-check-${record.socket}`"
              @change="handleToggleEnabled(record.socket, $event)"
            />
          </template>
        </template>
      </ATable>
    </ACard>

    <SocketProbeModal
      v-model:open="probeModalVisible"
      :socket="probeTarget"
      :probe-kinds="probeKinds"
      @saved="loadData"
    />

    <!-- Upstreams whose servers a discovery plugin keeps in step. -->
    <div class="mt-4">
      <UpstreamDiscoveries />
    </div>
  </div>
</template>

<style scoped lang="less">
.socket-tag {
  font-family: 'Monaco', 'Menlo', 'Ubuntu Mono', monospace;
  font-size: 12px;

  .target-type-icon {
    display: inline-block;
    width: 12px;
    height: 12px;
    line-height: 12px;
    text-align: center;
    border-radius: 2px;
    font-weight: bold;
    font-size: 10px;
    flex-shrink: 0;
  }
}
</style>
