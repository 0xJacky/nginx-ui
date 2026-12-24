<script setup lang="ts">
import type { InspectColumn } from './composables/useInspectTable'
import type { BlocklistSource } from '@/api/blocklist'
import type { InspectBlock, InspectStatus } from '@/api/inspect'
import { PlusOutlined, ReloadOutlined } from '@antdv-next/icons'
import dayjs from 'dayjs'
import blocklistSource from '@/api/blocklist'
import inspect, { INSPECT_BLOCKLIST_KIND } from '@/api/inspect'
import { useReadOnly } from '@/composables/useReadOnly'
import ApplyBlocklistModal from '@/views/security/components/ApplyBlocklistModal.vue'
import BlockModal from './components/BlockModal.vue'
import ColumnSettings from './components/ColumnSettings.vue'
import { useInspectTable } from './composables/useInspectTable'
import { useTimeFormat } from './composables/useTimeFormat'
import { addressScope, addressScopeLabel, countryLabel } from './labels'

const { isReadOnly } = useReadOnly()
const { message } = useGlobalApp()

const status = ref<InspectStatus | null>(null)
const blocks = ref<InspectBlock[]>([])
const sources = ref<BlocklistSource[]>([])
const countryDb = ref(false)
const search = ref('')
const origin = ref<'all' | 'manual' | 'auto'>('all')
const isLoading = ref(false)
const isBlockOpen = ref(false)
const isApplyOpen = ref(false)
const isCreating = ref(false)
const removing = ref<Record<number, boolean>>({})

async function load() {
  isLoading.value = true
  try {
    const [s, list, src] = await Promise.all([
      inspect.getStatus(),
      inspect.getBlocks(),
      blocklistSource.getList({ kind: INSPECT_BLOCKLIST_KIND }).catch(() => ({ data: [] as BlocklistSource[] })),
    ])
    status.value = s
    blocks.value = list.blocks ?? []
    countryDb.value = list.country_db
    sources.value = (src.data ?? []).filter(x => x.kind === INSPECT_BLOCKLIST_KIND)
  }
  catch {
    // The request layer shows the error.
  }
  finally {
    isLoading.value = false
  }
}

onMounted(load)

const source = computed(() => sources.value.find(s => s.enabled) ?? sources.value[0] ?? null)
const usedBy = computed(() => source.value?.used_by ?? [])

/** Blocks deny nothing until a source of the inspection kind is applied. */
const enforcement = computed(() => {
  if (!source.value)
    return 'none'
  if (!source.value.enabled)
    return 'disabled'
  if (!usedBy.value.length)
    return 'unused'
  return 'active'
})

async function createSource() {
  isCreating.value = true
  try {
    const created = await blocklistSource.createItem({
      name: $gettext('Traffic inspection blocks'),
      kind: INSPECT_BLOCKLIST_KIND,
      config: {},
      enabled: true,
    })
    sources.value = [created]
    isApplyOpen.value = true
  }
  catch {
    // The request layer shows the error.
  }
  finally {
    isCreating.value = false
  }
}

async function remove(block: InspectBlock) {
  removing.value[block.id] = true
  try {
    await inspect.removeBlock(block.id)
    message.success($gettext('Block removed'))
    await load()
  }
  catch {
    // The request layer shows the error.
  }
  finally {
    removing.value[block.id] = false
  }
}

const visible = computed(() => {
  const term = search.value.trim().toLowerCase()
  return blocks.value.filter(b => (origin.value === 'all' || b.origin === origin.value)
    && (!term || [b.cidr, b.country, b.reason, b.rule].some(v => v?.toLowerCase().includes(term))))
})

const originOptions = computed(() => [
  {
    label: $gettext('All'),
    value: 'all',
  },
  {
    label: $gettext('Manual'),
    value: 'manual',
  },
  {
    label: $gettext('Automatic'),
    value: 'auto',
  },
])

const { formatTime, fullTime } = useTimeFormat()

function timeOf(value: string | null | undefined) {
  return value
    ? dayjs(value).valueOf()
    : Number.MAX_SAFE_INTEGER
}

const columnDefs = computed<InspectColumn<InspectBlock>[]>(() => [
  {
    title: $gettext('Blocked'),
    key: 'target',
    width: 240,
    compare: (a, b) => (a.country || a.cidr).localeCompare(b.country || b.cidr),
  },
  {
    title: $gettext('Origin'),
    key: 'origin',
    width: 120,
    compare: (a, b) => a.origin.localeCompare(b.origin),
  },
  {
    title: $gettext('Reason'),
    key: 'reason',
    width: 320,
    ellipsis: true,
  },
  {
    title: $gettext('Since'),
    key: 'created_at',
    width: 170,
    compare: (a, b) => timeOf(a.created_at) - timeOf(b.created_at),
  },
  {
    title: $gettext('Ends'),
    key: 'expires_at',
    width: 170,
    compare: (a, b) => timeOf(a.expires_at) - timeOf(b.expires_at),
  },
  {
    title: $gettext('Actions'),
    key: 'actions',
    width: 110,
    pin: 'right',
    fixed: true,
  },
])

const table = useInspectTable<InspectBlock>('blocks', columnDefs)
</script>

<template>
  <div>
    <AAlert v-if="enforcement !== 'active'" class="mb-4" show-icon type="warning">
      <template #title>
        {{ $gettext('Blocks are recorded but not enforced') }}
      </template>
      <template #description>
        <template v-if="enforcement === 'none'">
          {{ $gettext('Nginx denies these clients once a blocklist source of traffic inspection blocks is applied to sites.') }}
        </template>
        <template v-else-if="enforcement === 'disabled'">
          {{ $gettext('The blocklist source of traffic inspection blocks is disabled.') }}
        </template>
        <template v-else>
          {{ $gettext('The blocklist source of traffic inspection blocks is not applied to any site yet.') }}
        </template>
      </template>
      <template v-if="!isReadOnly" #action>
        <AButton v-if="enforcement === 'none'" size="small" type="primary" :loading="isCreating" @click="createSource">
          {{ $gettext('Enforce on sites') }}
        </AButton>
        <AButton v-else-if="enforcement === 'unused'" size="small" type="primary" @click="isApplyOpen = true">
          {{ $gettext('Choose sites') }}
        </AButton>
        <RouterLink v-else to="/blocklists">
          <AButton size="small">
            {{ $gettext('Open blocklists') }}
          </AButton>
        </RouterLink>
      </template>
    </AAlert>

    <ACard size="small" :title="$gettext('Blocks')">
      <template #extra>
        <ASpace>
          <template v-if="enforcement === 'active'">
            <span class="text-xs text-gray-500 dark:text-gray-400">
              {{ $ngettext('Enforced on %{n} site', 'Enforced on %{n} sites', usedBy.length, { n: String(usedBy.length) }) }}
            </span>
            <AButton v-if="!isReadOnly" size="small" @click="isApplyOpen = true">
              {{ $gettext('Choose sites') }}
            </AButton>
          </template>
          <ATag :color="status?.mode === 'enforce' ? 'error' : 'default'">
            {{ status?.mode === 'enforce' ? $gettext('Enforce mode: automatic blocks on') : $gettext('Observe mode') }}
          </ATag>
          <AButton :loading="isLoading" :aria-label="$gettext('Reload')" @click="load">
            <template #icon>
              <ReloadOutlined />
            </template>
          </AButton>
          <AButton v-if="!isReadOnly" type="primary" @click="isBlockOpen = true">
            <template #icon>
              <PlusOutlined />
            </template>
            {{ $gettext('Block') }}
          </AButton>
        </ASpace>
      </template>

      <AFlex wrap gap="small" align="center" class="mb-4">
        <AInputSearch v-model:value="search" class="w-full md:w-72" allow-clear :placeholder="$gettext('Search address, country or reason')" />
        <ASegmented v-model:value="origin" :options="originOptions" />
        <div class="flex-1" />
        <ColumnSettings
          :choices="table.choices.value"
          @visible="table.setVisible"
          @move="table.move"
          @reset="table.reset"
        />
      </AFlex>

      <ATable
        size="small"
        :columns="table.columns.value"
        :data-source="visible"
        :loading="isLoading"
        :pagination="{ pageSize: 50, hideOnSinglePage: true, showSizeChanger: false }"
        :scroll="{ x: table.scrollX.value }"
        row-key="id"
        @resize-column="table.onResize"
      >
        <template #bodyCell="{ column, record }">
          <template v-if="column.key === 'target'">
            <template v-if="record.country">
              {{ countryLabel(record.country) }}
            </template>
            <template v-else>
              <span class="tabular-nums">{{ record.cidr }}</span>
              <ATag v-if="addressScope(record.cidr.split('/')[0])" class="ml-2">
                {{ addressScopeLabel(addressScope(record.cidr.split('/')[0])) }}
              </ATag>
            </template>
          </template>
          <template v-else-if="column.key === 'origin'">
            <ATag :color="record.origin === 'auto' ? 'purple' : 'blue'">
              {{ record.origin === 'auto' ? $gettext('Automatic') : $gettext('Manual') }}
            </ATag>
          </template>
          <template v-else-if="column.key === 'reason'">
            {{ record.reason }}
            <span v-if="record.created_by" class="text-xs text-gray-500 dark:text-gray-400"> · {{ record.created_by }}</span>
          </template>
          <template v-else-if="column.key === 'created_at'">
            <ATooltip :title="fullTime(record.created_at)">
              {{ formatTime(record.created_at) }}
            </ATooltip>
          </template>
          <template v-else-if="column.key === 'expires_at'">
            <ATooltip v-if="record.expires_at" :title="fullTime(record.expires_at)">
              {{ formatTime(record.expires_at) }}
            </ATooltip>
            <span v-else>{{ $gettext('Until removed') }}</span>
          </template>
          <template v-else-if="column.key === 'actions'">
            <APopconfirm
              v-if="!isReadOnly"
              :title="$gettext('Remove this block?')"
              @confirm="remove(record)"
            >
              <AButton size="small" :loading="removing[record.id]">
                {{ $gettext('Remove') }}
              </AButton>
            </APopconfirm>
          </template>
        </template>
      </ATable>
    </ACard>

    <BlockModal v-model:open="isBlockOpen" :country-available="countryDb" @blocked="load" />
    <ApplyBlocklistModal v-model:open="isApplyOpen" :source="source" @applied="load" />
  </div>
</template>
