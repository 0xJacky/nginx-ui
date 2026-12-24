<script setup lang="ts">
import type { InspectBlock, InspectClient, InspectStatus } from '@/api/inspect'
import { ReloadOutlined, StopOutlined, UnorderedListOutlined } from '@antdv-next/icons'
import dayjs from 'dayjs'
import relativeTime from 'dayjs/plugin/relativeTime'
import inspect from '@/api/inspect'
import BlockModal from './components/BlockModal.vue'
import InspectStatusAlert from './components/InspectStatusAlert.vue'
import { formatCount } from './labels'

dayjs.extend(relativeTime)

const router = useRouter()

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

const columns = computed(() => [
  {
    title: $gettext('Client'),
    key: 'addr',
    width: 200,
  },
  {
    title: $gettext('Risk Score'),
    key: 'score',
    width: 200,
  },
  {
    title: $gettext('Requests'),
    key: 'requests',
    width: 100,
    align: 'right' as const,
  },
  {
    title: $gettext('Errors'),
    key: 'errors',
    width: 90,
    align: 'right' as const,
  },
  {
    title: $gettext('Findings'),
    key: 'findings',
    width: 90,
    align: 'right' as const,
  },
  {
    title: $gettext('Recent Rules'),
    key: 'last_rules',
  },
  {
    title: $gettext('Last Seen'),
    key: 'last_seen',
    width: 130,
  },
  {
    title: $gettext('Actions'),
    key: 'actions',
    width: 200,
    fixed: 'right' as const,
  },
])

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
      </AFlex>
      <ATable
        size="small"
        :columns="columns"
        :data-source="visible"
        :loading="isLoading"
        :pagination="{ pageSize: 50, hideOnSinglePage: true, showSizeChanger: false }"
        :scroll="{ x: 1100 }"
        row-key="addr"
      >
        <template #bodyCell="{ column, record }">
          <template v-if="column.key === 'addr'">
            <span class="tabular-nums">{{ record.addr }}</span>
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
          <template v-else-if="column.key === 'last_rules'">
            <ATag v-for="rule in record.last_rules ?? []" :key="rule">
              {{ rule }}
            </ATag>
          </template>
          <template v-else-if="column.key === 'last_seen'">
            <ATooltip :title="dayjs(record.last_seen).format('YYYY-MM-DD HH:mm:ss')">
              {{ dayjs(record.last_seen).fromNow() }}
            </ATooltip>
          </template>
          <template v-else-if="column.key === 'actions'">
            <ASpace>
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
