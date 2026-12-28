<script setup lang="ts">
import type { InspectColumn } from './composables/useInspectTable'
import type { InspectBlock, InspectClient, InspectStatus } from '@/api/inspect'
import { ReloadOutlined, StopOutlined, UnorderedListOutlined } from '@antdv-next/icons'
import { breakpointsAntDesign, useBreakpoints } from '@vueuse/core'
import dayjs from 'dayjs'
import inspect from '@/api/inspect'
import { useReadOnly } from '@/composables/useReadOnly'
import { bytesToSize } from '@/lib/helper'
import BlockModal from './components/BlockModal.vue'
import ColumnSettings from './components/ColumnSettings.vue'
import InspectStatusAlert from './components/InspectStatusAlert.vue'
import { inspectTableClass, useInspectTable } from './composables/useInspectTable'
import { useTimeFormat } from './composables/useTimeFormat'
import { addressScope, addressScopeLabel, formatCount } from './labels'

const router = useRouter()
const { isReadOnly } = useReadOnly()

const status = ref<InspectStatus | null>(null)
const clients = ref<InspectClient[]>([])
const blocks = ref<InspectBlock[]>([])
const search = ref('')
const isLoading = ref(false)
const isBlockOpen = ref(false)
const blockTarget = ref<InspectClient | null>(null)

async function load() {
  isLoading.value = true
  try {
    status.value = await inspect.getStatus()
    if (!status.value.running)
      return
    const [c, b] = await Promise.all([
      inspect.getClients(200),
      inspect.getBlocks(),
    ])
    clients.value = c.clients ?? []
    blocks.value = b.blocks ?? []
  }
  catch {
    // The request layer shows the error.
  }
  finally {
    isLoading.value = false
  }
}

onMounted(load)

const blocked = computed(() => new Set(blocks.value.map(b => b.cidr).filter(Boolean)))

const visible = computed(() => {
  const term = search.value.trim().toLowerCase()
  return term
    ? clients.value.filter(c => c.addr.toLowerCase().includes(term) || (c.last_rules ?? []).some(r => r.includes(term)))
    : clients.value
})

const maxScore = computed(() => Math.max(1, ...clients.value.map(c => c.score)))

const { formatTime, fullTime } = useTimeFormat()

const isNarrow = useBreakpoints(breakpointsAntDesign).smaller('sm')

const columnDefs = computed<InspectColumn<InspectClient>[]>(() => [
  {
    title: $gettext('Client'),
    key: 'addr',
    width: 240,
    compare: (a, b) => a.addr.localeCompare(b.addr),
  },
  {
    title: $gettext('Risk Score'),
    key: 'score',
    width: 200,
    compare: (a, b) => a.score - b.score,
  },
  {
    title: $gettext('Requests'),
    key: 'requests',
    width: 140,
    align: 'right',
    compare: (a, b) => a.requests - b.requests,
  },
  {
    title: $gettext('Errors'),
    key: 'errors',
    width: 100,
    align: 'right',
    compare: (a, b) => a.errors - b.errors,
  },
  {
    title: $gettext('Sent'),
    key: 'bytes_sent',
    width: 130,
    align: 'right',
    compare: (a, b) => (a.bytes_sent ?? 0) - (b.bytes_sent ?? 0),
  },
  {
    title: $gettext('Received'),
    key: 'bytes_received',
    width: 130,
    align: 'right',
    compare: (a, b) => (a.bytes_received ?? 0) - (b.bytes_received ?? 0),
  },
  {
    title: $gettext('Findings'),
    key: 'findings',
    width: 160,
    align: 'right',
    compare: (a, b) => a.findings - b.findings,
  },
  {
    title: $gettext('Recent Rules'),
    key: 'last_rules',
    width: 260,
  },
  {
    title: $gettext('First Seen'),
    key: 'first_seen',
    width: 160,
    hidden: true,
    compare: (a, b) => dayjs(a.first_seen).valueOf() - dayjs(b.first_seen).valueOf(),
  },
  {
    title: $gettext('Last Seen'),
    key: 'last_seen',
    width: 160,
    compare: (a, b) => dayjs(a.last_seen).valueOf() - dayjs(b.last_seen).valueOf(),
  },
  {
    title: $gettext('Actions'),
    key: 'actions',
    width: 260,
    // Pinned, it would cover most of a phone screen.
    pin: isNarrow.value ? undefined : 'right',
    fixed: true,
  },
])

const table = useInspectTable<InspectClient>('clients', columnDefs)

function showEvents(client: InspectClient) {
  router.push({
    path: '/intelligence/events',
    query: { client: client.addr, range: '24h' },
  })
}

function openBlock(client: InspectClient) {
  blockTarget.value = client
  isBlockOpen.value = true
}
</script>

<template>
  <div>
    <InspectStatusAlert :status="status" />
    <ACard size="small" :title="$gettext('Clients by Risk')">
      <template #extra>
        <AButton :loading="isLoading" :aria-label="$gettext('Reload')" @click="load">
          <template #icon>
            <ReloadOutlined />
          </template>
        </AButton>
      </template>
      <AFlex wrap gap="small" align="center" class="mb-4">
        <AInputSearch
          v-model:value="search"
          class="w-full md:w-80"
          allow-clear
          :placeholder="$gettext('Search address or rule')"
        />
        <span class="text-xs text-gray-500 dark:text-gray-400">
          {{ $gettext('Scores decay by half every hour. Clients are tracked since inspection started.') }}
        </span>
        <div class="flex-1" />
        <ColumnSettings
          :choices="table.choices.value"
          @visible="table.setVisible"
          @move="table.move"
          @reset="table.reset"
        />
      </AFlex>
      <ATable
        :class="inspectTableClass"
        size="small"
        :columns="table.columns.value"
        :data-source="visible"
        :loading="isLoading"
        :pagination="{ pageSize: 50, hideOnSinglePage: true, showSizeChanger: false }"
        :scroll="{ x: table.scrollX.value }"
        row-key="addr"
        @resize-column="table.onResize"
      >
        <template #bodyCell="{ column, record }">
          <template v-if="column.key === 'addr'">
            <span class="tabular-nums">{{ record.addr }}</span>
            <ATag v-if="addressScope(record.addr)" class="ml-2">
              {{ addressScopeLabel(addressScope(record.addr)) }}
            </ATag>
            <ATag v-if="blocked.has(record.addr)" color="error" class="ml-2">
              <StopOutlined />
              {{ $gettext('Blocked') }}
            </ATag>
          </template>
          <template v-else-if="column.key === 'score'">
            <AFlex align="center" gap="small">
              <AProgress
                class="!m-0 flex-1"
                :percent="Math.round(record.score / maxScore * 100)"
                :show-info="false"
                size="small"
                :stroke-color="record.score >= 20 ? '#ec4647' : '#257de0'"
              />
              <span class="w-10 text-right tabular-nums">{{ Math.round(record.score) }}</span>
            </AFlex>
          </template>
          <template v-else-if="['requests', 'errors', 'findings'].includes(String(column.key))">
            <span class="tabular-nums">{{ formatCount(record[column.key as 'requests']) }}</span>
          </template>
          <template v-else-if="column.key === 'bytes_sent' || column.key === 'bytes_received'">
            <span class="tabular-nums">{{ bytesToSize(record[column.key] ?? 0) }}</span>
          </template>
          <template v-else-if="column.key === 'last_rules'">
            <ATag v-for="rule in record.last_rules ?? []" :key="rule">
              {{ rule }}
            </ATag>
          </template>
          <template v-else-if="column.key === 'first_seen'">
            <ATooltip :title="fullTime(record.first_seen)">
              {{ formatTime(record.first_seen) }}
            </ATooltip>
          </template>
          <template v-else-if="column.key === 'last_seen'">
            <ATooltip :title="fullTime(record.last_seen)">
              {{ formatTime(record.last_seen) }}
            </ATooltip>
          </template>
          <template v-else-if="column.key === 'actions'">
            <ASpace v-if="!isReadOnly">
              <AButton size="small" @click="showEvents(record)">
                <template #icon>
                  <UnorderedListOutlined />
                </template>
                {{ $gettext('Requests') }}
              </AButton>
              <AButton size="small" danger :disabled="blocked.has(record.addr)" @click="openBlock(record)">
                <template #icon>
                  <StopOutlined />
                </template>
                {{ $gettext('Block') }}
              </AButton>
            </ASpace>
          </template>
        </template>
      </ATable>
    </ACard>

    <BlockModal
      v-model:open="isBlockOpen"
      :cidr="blockTarget?.addr"
      :reason="blockTarget?.last_rules?.join(', ')"
      @blocked="load"
    />
  </div>
</template>
