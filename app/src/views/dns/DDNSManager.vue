<script setup lang="ts">
import type { DDNSDomainItem, DDNSIPVersion, DNSRecord, UpdateDDNSPayload } from '@/api/dns'
import { InfoCircleOutlined, ReloadOutlined, SearchOutlined } from '@antdv-next/icons'
import { message } from 'antdv-next'
import dayjs from 'dayjs'
import { computed, onMounted, ref, watch } from 'vue'
import { dnsApi } from '@/api/dns'
import { useReadOnly } from '@/composables/useReadOnly'
import { localizeRemovedMessage } from '@/lib/helper/removedMessage'
import { useDnsStore } from '@/pinia/moudule/dns'
import { translatePluginText } from '@/plugin/text'
import { toUnicodeDomain } from '@/utils/idnDomain'

const { isReadOnly } = useReadOnly()

const store = useDnsStore()

const loading = computed(() => store.ddnsListLoading)
const items = computed(() => store.ddnsList)
const searchKeyword = ref('')

const drawerOpen = ref(false)
const saving = ref(false)
const deletingDomainId = ref<number | null>(null)
const currentDomain = ref<DDNSDomainItem | null>(null)
const ddnsForm = ref<UpdateDDNSPayload>({
  enabled: false,
  interval_seconds: 300,
  ip_version: 'ipv4_ipv6',
  cleanup_conflicting_records: true,
  record_ids: [],
})

const records = ref<DNSRecord[]>([])
const recordsLoading = ref(false)

const filteredItems = computed(() => {
  const keyword = searchKeyword.value.trim().toLowerCase()
  if (!keyword)
    return items.value

  return items.value.filter(item => matchKeyword(item, keyword))
})

const ipVersionOptions: Array<{ value: DDNSIPVersion, label: string }> = [
  {
    value: 'ipv4',
    label: $gettext('IPv4 only'),
  },
  {
    value: 'ipv6',
    label: $gettext('IPv6 only'),
  },
  {
    value: 'ipv4_ipv6',
    label: $gettext('IPv4 then IPv6'),
  },
  {
    value: 'ipv6_ipv4',
    label: $gettext('IPv6 then IPv4'),
  },
]

function normalizeRecordType(value?: string) {
  return value?.toUpperCase?.() ?? ''
}

function formatRecordName(name: string, zone?: string) {
  const normalizedName = name.trim().replace(/\.$/, '')
  const normalizedZone = zone?.trim().replace(/\.$/, '') ?? ''
  if (!normalizedZone || !normalizedName)
    return normalizedName
  if (normalizedName === '@')
    return normalizedZone

  const lowerName = normalizedName.toLowerCase()
  const lowerZone = normalizedZone.toLowerCase()
  if (lowerName === lowerZone || lowerName.endsWith(`.${lowerZone}`))
    return normalizedName

  return `${normalizedName}.${normalizedZone}`
}

function formatRecordLabel(name: string, type: string, zone?: string) {
  // Zones are stored as punycode; decode for display only.
  return `${toUnicodeDomain(formatRecordName(name, zone))} (${normalizeRecordType(type)})`
}

function isRecordAllowedByIPVersion(recordType: string, ipVersion: DDNSIPVersion) {
  const type = normalizeRecordType(recordType)
  if (ipVersion === 'ipv4')
    return type === 'A'
  if (ipVersion === 'ipv6')
    return type === 'AAAA'
  return type === 'A' || type === 'AAAA'
}

const isDualStackMode = computed(() =>
  ddnsForm.value.ip_version === 'ipv4_ipv6'
  || ddnsForm.value.ip_version === 'ipv6_ipv4',
)

// A/AAAA records that share a name with a selected record but are not selected
// themselves. DDNS never changes them, whatever the IP version or cleanup mode.
const unmanagedSiblingRecords = computed(() => {
  const selectedIds = new Set(ddnsForm.value.record_ids)
  const managedNames = new Set<string>()
  ddnsForm.value.record_ids.forEach(id => {
    const rec
      = records.value.find(r => r.id === id)
        ?? currentDomain.value?.config.targets?.find(t => t.id === id)
    if (rec)
      managedNames.add(rec.name.toLowerCase())
  })
  return records.value.filter(r => {
    const type = normalizeRecordType(r.type)
    return (type === 'A' || type === 'AAAA')
      && !selectedIds.has(r.id)
      && managedNames.has(r.name.toLowerCase())
  })
})

const siblingNoticeText = computed(() => {
  if (ddnsForm.value.ip_version === 'ipv4')
    return $gettext('AAAA records at the same names are not managed in IPv4 only mode. They remain unchanged in DNS.')
  if (ddnsForm.value.ip_version === 'ipv6')
    return $gettext('A records at the same names are not managed in IPv6 only mode. They remain unchanged in DNS.')
  return $gettext('Unselected records at the same names are not managed. They remain unchanged in DNS.')
})

const recordOptions = computed(() => {
  const opts = new Map<string, { value: string, label: string }>()
  records.value
    .filter(item => isRecordAllowedByIPVersion(item.type, ddnsForm.value.ip_version))
    .forEach(item => {
      opts.set(item.id, {
        value: item.id,
        label: formatRecordLabel(item.name, item.type, currentDomain.value?.domain),
      })
    })

  currentDomain.value?.config.targets
    ?.filter(target => isRecordAllowedByIPVersion(target.type, ddnsForm.value.ip_version))
    .forEach(target => {
      opts.set(target.id, {
        value: target.id,
        label: formatRecordLabel(target.name, target.type, currentDomain.value?.domain),
      })
    })

  return [
    ...opts.values(),
  ]
})

function filterRecordOption(input: string, option?: { label: string, value: string }) {
  if (!option)
    return false
  const keyword = input.toLowerCase()
  return option.label.toLowerCase().includes(keyword)
}

function normalizeText(value?: string | null) {
  return value?.toLowerCase().trim() ?? ''
}

function hasDDNSConfig(item: DDNSDomainItem) {
  const config = item.config
  return config.enabled
    || Boolean(config.targets?.length)
    || Boolean(config.last_run_at)
    || Boolean(config.last_error)
    || Boolean(config.last_ipv4)
    || Boolean(config.last_ipv6)
}

function matchKeyword(item: DDNSDomainItem, keyword: string) {
  const targetText = item.config.targets
    ?.map(target => `${target.name} ${target.type}`)
    .join(' ')

  return [
    item.domain,
    // The table shows the decoded spelling, so searching it must work too.
    toUnicodeDomain(item.domain),
    item.credential_name,
    item.credential_provider,
    targetText,
    item.config.enabled ? 'enabled' : 'disabled',
  ].some(value => normalizeText(value).includes(keyword))
}

const columns = [
  {
    title: $gettext('Domain'),
    dataIndex: 'domain',
    key: 'domain',
    render: (_value: unknown, record: DDNSDomainItem) => toUnicodeDomain(record.domain),
  },
  {
    title: $gettext('Credential'),
    key: 'credential',
    render: (_value: unknown, record: DDNSDomainItem) => record.credential_name ?? '-',
  },
  {
    title: $gettext('Provider'),
    key: 'provider',
    render: (_value: unknown, record: DDNSDomainItem) => record.credential_provider
      ? translatePluginText(record.credential_provider)
      : '-',
  },
  {
    title: $gettext('Status'),
    key: 'status',
  },
  {
    title: $gettext('Interval'),
    key: 'interval',
  },
  {
    title: $gettext('Targets'),
    key: 'targets',
  },
  {
    title: $gettext('Last run'),
    key: 'last',
  },
  {
    title: $gettext('Actions'),
    key: 'actions',
  },
]

async function init() {
  await store.fetchDDNSList()
}

function formatTime(value?: string) {
  if (!value)
    return $gettext('Not run yet')
  return dayjs(value).format('YYYY-MM-DD HH:mm:ss')
}

async function openDrawer(record: DDNSDomainItem) {
  currentDomain.value = record
  records.value = []
  ddnsForm.value = {
    enabled: record.config.enabled,
    interval_seconds: record.config.interval_seconds,
    ip_version: record.config.ip_version ?? 'ipv4_ipv6',
    cleanup_conflicting_records: record.config.cleanup_conflicting_records ?? true,
    record_ids: record.config.targets?.map(t => t.id) ?? [],
  }
  drawerOpen.value = true
  await loadRecords(record.id)
  handleIPVersionChange()
}

async function loadRecords(domainId: number) {
  recordsLoading.value = true
  try {
    const res = await dnsApi.listAllRecords(domainId)
    records.value = res.data
  }
  finally {
    recordsLoading.value = false
  }
}

function closeDrawer() {
  drawerOpen.value = false
  currentDomain.value = null
  records.value = []
}

function handleIPVersionChange() {
  const allowedIds = new Set(recordOptions.value.map(option => option.value))
  ddnsForm.value.record_ids = ddnsForm.value.record_ids.filter(id => allowedIds.has(id))
}

async function saveDDNS() {
  if (!currentDomain.value)
    return
  saving.value = true
  try {
    const res = await store.updateDDNSConfig(currentDomain.value.id, ddnsForm.value)
    await store.refreshDDNSItem(currentDomain.value.id)
    message.success($gettext('DDNS saved'))
    const deleted = res?.deleted_records ?? []
    if (deleted.length > 0) {
      message.info(
        $gettext(
          'Removed %{count} conflicting record(s): %{names}',
          {
            count: String(deleted.length),
            names: deleted.map(r => `${r.name} (${r.type})`).join(', '),
          },
        ),
      )
    }
    closeDrawer()
  }
  finally {
    saving.value = false
  }
}

async function deleteDDNS(record: DDNSDomainItem) {
  deletingDomainId.value = record.id
  try {
    await store.deleteDDNSConfig(record.id)
    await store.refreshDDNSItem(record.id)
    if (currentDomain.value?.id === record.id)
      closeDrawer()
    message.success($gettext('DDNS config deleted'))
  }
  finally {
    deletingDomainId.value = null
  }
}

onMounted(() => {
  init()
})

watch(() => ddnsForm.value.ip_version, handleIPVersionChange)
</script>

<template>
  <div class="ddns-page">
    <ACard
      class="ddns-card"
      :styles="{ header: { paddingInline: '20px' }, body: { padding: '20px' } }"
    >
      <template #title>
        <ASpace align="center">
          {{ $gettext('DDNS Overview') }}
        </ASpace>
      </template>
      <template #extra>
        <div class="toolbar">
          <AInput
            v-model:value="searchKeyword"
            allow-clear
            :placeholder="$gettext('Search domain, provider or target')"
            class="toolbar-search"
          >
            <template #prefix>
              <SearchOutlined />
            </template>
          </AInput>
          <AButton size="middle" :loading="loading" @click="init">
            <template #icon>
              <ReloadOutlined />
            </template>
            {{ $gettext('Refresh') }}
          </AButton>
        </div>
      </template>

      <AAlert
        class="mb-4"
        type="info"
        show-icon
        :title="$gettext('DDNS updates records within a DNS zone')"
        :description="$gettext('Configure a zone, then select the A/AAAA records to update. For ddns.example.com, select the ddns record under example.com.')"
      />

      <ATable
        :loading="loading"
        :data-source="filteredItems"
        :columns="columns"
        row-key="id"
        :pagination="false"
        :scroll="{ x: 960 }"
      >
        <template #bodyCell="{ column, record }">
          <template v-if="column.key === 'status'">
            <ATag :color="record.config.enabled ? 'green' : 'default'">
              {{ record.config.enabled ? $gettext('Enabled') : $gettext('Disabled') }}
            </ATag>
            <div v-if="record.config.last_error" class="text-red-500 text-xs">
              {{ localizeRemovedMessage(record.config.last_error) }}
            </div>
          </template>
          <template v-else-if="column.key === 'interval'">
            {{ record.config.interval_seconds }}s
          </template>
          <template v-else-if="column.key === 'targets'">
            <ASpace wrap size="small">
              <ATag v-for="target in record.config.targets" :key="target.id">
                {{ formatRecordLabel(target.name, target.type, record.domain) }}
              </ATag>
              <span v-if="!record.config.targets?.length">-</span>
            </ASpace>
          </template>
          <template v-else-if="column.key === 'last'">
            <div>{{ formatTime(record.config.last_run_at) }}</div>
            <div class="text-xs text-gray-500">
              IPv4: {{ record.config.last_ipv4 || '-' }} | IPv6: {{ record.config.last_ipv6 || '-' }}
            </div>
          </template>
          <template v-else-if="column.key === 'actions'">
            <ASpace size="small" wrap>
              <AButton size="small" type="link" @click="openDrawer(record as DDNSDomainItem)">
                {{ $gettext('Configure') }}
              </AButton>
              <APopconfirm
                :title="$gettext('Are you sure to delete this DDNS config?')"
                :disabled="isReadOnly || !hasDDNSConfig(record as DDNSDomainItem)"
                @confirm="deleteDDNS(record as DDNSDomainItem)"
              >
                <AButton
                  size="small"
                  type="link"
                  danger
                  :disabled="isReadOnly || !hasDDNSConfig(record as DDNSDomainItem)"
                  :loading="deletingDomainId === (record as DDNSDomainItem).id"
                >
                  {{ $gettext('Delete') }}
                </AButton>
              </APopconfirm>
            </ASpace>
          </template>
        </template>
      </ATable>
    </ACard>

    <ADrawer
      :open="drawerOpen"
      :title="currentDomain ? `${$gettext('Configure DDNS')} - ${toUnicodeDomain(currentDomain.domain)}` : ''"
      :size="520"
      @close="closeDrawer"
    >
      <ASkeleton v-if="recordsLoading" active />
      <template v-else>
        <AForm layout="vertical">
          <AFormItem :label="$gettext('Enable DDNS')">
            <ASwitch v-model:checked="ddnsForm.enabled" />
          </AFormItem>
          <AFormItem :label="$gettext('IP Version')">
            <ASelect
              v-model:value="ddnsForm.ip_version"
              :options="ipVersionOptions"
              :disabled="!ddnsForm.enabled"
            />
          </AFormItem>
          <AFormItem
            v-if="isDualStackMode"
            :label="$gettext('Clean up conflicting records')"
          >
            <ASwitch
              v-model:checked="ddnsForm.cleanup_conflicting_records"
              :disabled="!ddnsForm.enabled"
            />
            <div class="text-xs text-gray-500 mt-1">
              {{ $gettext('When enabled, DDNS completes names whose A/AAAA records are all selected: it creates the missing sibling record and removes selected records whose IP family is unreachable. Records you leave unselected are never changed. Disable to update only the selected records and never create or delete any.') }}
            </div>
          </AFormItem>
          <AFormItem :label="$gettext('Records to update')">
            <ASelect
              v-model:value="ddnsForm.record_ids"
              mode="multiple"
              show-search
              :filter-option="(filterRecordOption as any)"
              :options="recordOptions"
              :placeholder="$gettext('Select A/AAAA records to update')"
              :disabled="!ddnsForm.enabled"
            />
            <div v-if="unmanagedSiblingRecords.length" class="text-xs mt-2" style="color: var(--ant-color-info)">
              <InfoCircleOutlined />
              {{ siblingNoticeText }}
              <ATag
                v-for="r in unmanagedSiblingRecords"
                :key="r.id"
                color="blue"
                class="mt-1"
              >
                {{ r.name }} ({{ normalizeRecordType(r.type) }})
              </ATag>
            </div>
          </AFormItem>
          <AFormItem :label="$gettext('Interval (seconds)')">
            <AInputNumber
              v-model:value="ddnsForm.interval_seconds"
              :min="60"
              :step="60"
              :disabled="!ddnsForm.enabled"
              style="width: 200px"
            />
          </AFormItem>
        </AForm>
        <div class="flex gap-2 mt-4">
          <AButton @click="closeDrawer">
            {{ $gettext('Cancel') }}
          </AButton>
          <AButton type="primary" :loading="saving" @click="saveDDNS">
            {{ $gettext('Save') }}
          </AButton>
        </div>
      </template>
    </ADrawer>
  </div>
</template>

<style scoped>
.ddns-page {
  padding-bottom: 16px;
}

.toolbar {
  display: flex;
  gap: 12px;
  align-items: center;
}

.toolbar-search {
  width: min(320px, 55vw);
}
</style>
