<script setup lang="tsx">
import type { Cert, CertListCounts, CertListFilter, DiscoveredCertificatePair } from '@/api/cert'
import type { CertAdvisoryCounts, CertAdvisorySeverity } from '@/api/cert_advisory'
import { EllipsisOutlined, ReloadOutlined, SafetyCertificateOutlined, SearchOutlined } from '@antdv-next/icons'
import { useMediaQuery, watchDebounced } from '@vueuse/core'
import { message, Tag } from 'antdv-next'
import cert from '@/api/cert'
import certAdvisory from '@/api/cert_advisory'
import { useReadOnly } from '@/composables/useReadOnly'
import { useGlobalStore } from '@/pinia'
import { worstSeverity } from '../certAdvisory'
import { isAcmeCert } from '../certState'
import CertAdvisoryGuide from '../components/advisory/CertAdvisoryGuide.vue'
import WildcardCertificate from '../components/DNSIssueCertificate.vue'
import ReplaceOnTargets from '../components/replace/ReplaceOnTargets.vue'
import { canReplaceOnTargets } from '../components/replace/replaceTargets'
import RetryCert from '../components/RetryCert.vue'
import { certListColumns, certListNarrowColumns } from './listColumns'

const { isReadOnly } = useReadOnly()

const refWildcard = ref()
const router = useRouter()

// ---- List ------------------------------------------------------------------

const rows = ref<Cert[]>([])
const loading = ref(false)
const keyword = ref('')
const filter = ref<CertListFilter>('all')
const page = ref(1)
const pageSize = ref(20)
const total = ref(0)
const counts = ref<CertListCounts>({
  all: 0,
  expiring: 0,
  failed: 0,
  expired: 0,
  needs_action: 0,
})

function countOf(value: CertListFilter) {
  return value === 'advisory'
    ? counts.value.needs_action
    : counts.value[value]
}

let listSeq = 0

async function loadList() {
  const seq = ++listSeq
  loading.value = true
  try {
    const r = await cert.get_overview_list({
      page: page.value,
      page_size: pageSize.value,
      keyword: keyword.value.trim() || undefined,
      state: filter.value === 'all'
        ? undefined
        : filter.value,
      with_counts: true,
    })
    if (seq !== listSeq)
      return
    rows.value = r.data ?? []
    total.value = r.pagination?.total ?? rows.value.length
    if (r.counts)
      counts.value = r.counts
  }
  finally {
    if (seq === listSeq)
      loading.value = false
  }
}

function refresh() {
  void loadList()
  void loadAdvisoryCounts()
}

// ---- Migration guide -------------------------------------------------------

// Findings, the node level one included, so the entry shows even when no
// certificate is affected.
const advisoryCounts = ref<CertAdvisoryCounts>({
  needs_action: 0,
  ignored: 0,
})
const advisorySeverity = ref<CertAdvisorySeverity>()
const guideOpen = ref(false)
const guideCertId = ref<number>()

async function loadAdvisoryCounts() {
  try {
    const r = await certAdvisory.get_list()
    advisoryCounts.value = r.counts
    advisorySeverity.value = worstSeverity(r.findings.filter(f => !f.ignored))
  }
  catch {
    // The request layer already shows the error.
  }
}

const showGuideEntry = computed(() => advisoryCounts.value.needs_action > 0
  || advisoryCounts.value.ignored > 0
  || counts.value.needs_action > 0)

function openGuide(record?: Cert) {
  guideCertId.value = record?.id
  guideOpen.value = true
}

watch(filter, () => {
  page.value = 1
  void loadList()
})

watchDebounced(keyword, () => {
  page.value = 1
  void loadList()
}, { debounce: 300 })

onMounted(() => {
  void loadList()
  void loadAdvisoryCounts()
})

const filterOptions = computed(() => [
  {
    value: 'all',
    label: $gettext('All'),
  },
  {
    value: 'expiring',
    label: $gettext('Expiring soon'),
  },
  {
    value: 'failed',
    label: $gettext('Renewal failed'),
  },
  {
    value: 'expired',
    label: $gettext('Expired'),
  },
  {
    value: 'advisory',
    label: $gettext('Needs action'),
  },
])

const pagination = computed(() => ({
  current: page.value,
  pageSize: pageSize.value,
  total: total.value,
  showSizeChanger: true,
  size: 'small' as const,
  onChange: (next: number, size: number) => {
    page.value = next
    pageSize.value = size
    void loadList()
  },
}))

function editCert(record: Cert) {
  router.push(`/certificates/${record.id}`)
}

const replaceOpen = ref(false)
const replaceCertId = ref<number>()

function moreMenu(record: Cert) {
  return {
    items: [
      {
        key: 'replace',
        label: $gettext('Replace on sites/streams'),
      },
    ],
    onClick: () => {
      replaceCertId.value = record.id
      replaceOpen.value = true
    },
  }
}

const isNarrow = useMediaQuery('(max-width: 575px)')

// Computed, so the titles follow a language switch.
const tableColumns = computed(() => isNarrow.value
  ? certListNarrowColumns(editCert, openGuide)
  : certListColumns(editCert, openGuide))

const globalStore = useGlobalStore()

const { processingStatus } = storeToRefs(globalStore)

const discoveryVisible = ref(false)
const discoveryLoading = ref(false)
const discoveryImporting = ref(false)
const discoveryCandidates = ref<DiscoveredCertificatePair[]>([])
const selectedDiscoveryKeys = ref<string[]>([])

function discoveryRowKey(record: DiscoveredCertificatePair) {
  return record.fingerprint || `${record.ssl_certificate_path}|${record.ssl_certificate_key_path}`
}

const discoveryRowSelection = computed(() => ({
  selectedRowKeys: selectedDiscoveryKeys.value,
  onChange: (keys: (string | number)[]) => {
    selectedDiscoveryKeys.value = keys.map(String)
  },
}))

const discoveryColumns = computed(() => [
  {
    title: $gettext('Name'),
    dataIndex: 'name',
  },
  {
    title: $gettext('Type'),
    render: () => (
      <Tag variant="filled" color="purple">
        {$gettext('General Certificate')}
      </Tag>
    ),
  },
  {
    title: $gettext('SSL Certificate Path'),
    dataIndex: 'ssl_certificate_path',
    ellipsis: true,
  },
  {
    title: $gettext('SSL Certificate Key Path'),
    dataIndex: 'ssl_certificate_key_path',
    ellipsis: true,
  },
  {
    title: $gettext('Not After'),
    render: (_value: unknown, record: DiscoveredCertificatePair) => {
      return record.certificate_info?.not_after ?? '-'
    },
  },
])

async function scanDiscoveredCertificates() {
  discoveryLoading.value = true
  try {
    const result = await cert.discover_new({
      new_only: true,
    })
    discoveryCandidates.value = result.candidates ?? []
    selectedDiscoveryKeys.value = discoveryCandidates.value.map(discoveryRowKey)
  }
  catch (error) {
    console.error(error)
    message.error($gettext('Failed to scan certificates'))
  }
  finally {
    discoveryLoading.value = false
  }
}

async function openDiscovery() {
  discoveryVisible.value = true
  await scanDiscoveredCertificates()
}

async function importSelectedDiscoveredCerts() {
  const selected = new Set(selectedDiscoveryKeys.value)
  const candidates = discoveryCandidates.value.filter(item => selected.has(discoveryRowKey(item)))
  if (!candidates.length) {
    message.warning($gettext('Please select at least one certificate'))
    return
  }

  discoveryImporting.value = true
  try {
    for (const item of candidates) {
      await cert.import_existing({
        name: item.name,
        ssl_certificate_path: item.ssl_certificate_path,
        ssl_certificate_key_path: item.ssl_certificate_key_path,
        key_type: item.key_type,
      })
    }
    message.success($gettext('Import successfully'))
    discoveryVisible.value = false
    refresh()
  }
  catch (error) {
    console.error(error)
    message.error($gettext('Failed to import certificate'))
  }
  finally {
    discoveryImporting.value = false
  }
}
</script>

<template>
  <ACard :title="$gettext('Certificates')">
    <template #extra>
      <AFlex wrap>
        <AButton v-if="!isReadOnly" type="link" size="small" @click="openDiscovery">
          {{ $gettext('Discover') }}
        </AButton>

        <AButton v-if="!isReadOnly" type="link" size="small" @click="$router.push('/certificates/import')">
          {{ $gettext('Import') }}
        </AButton>

        <AButton
          v-if="!isReadOnly"
          type="link"
          size="small"
          :disabled="processingStatus.auto_cert_processing"
          @click="() => refWildcard.open()"
        >
          {{ $gettext('Issue certificate') }}
        </AButton>
      </AFlex>
    </template>

    <div class="cert-toolbar">
      <AInput
        v-model:value="keyword"
        class="cert-search"
        :placeholder="$gettext('Search by name or domain')"
        allow-clear
      >
        <template #prefix>
          <SearchOutlined class="cert-muted" />
        </template>
      </AInput>
      <div class="cert-filter">
        <ASegmented v-model:value="filter" :options="filterOptions">
          <template #labelRender="option">
            <span>
              {{ option.label }}
              <span class="cert-filter-count">{{ countOf(option.value as CertListFilter) }}</span>
            </span>
          </template>
        </ASegmented>
      </div>
      <AButton
        v-if="showGuideEntry"
        class="cert-guide-entry"
        :aria-label="$gettext('Migration guide')"
        @click="openGuide()"
      >
        <template #icon>
          <SafetyCertificateOutlined />
        </template>
        <span class="certificate-action-label">{{ $gettext('Migration guide') }}</span>
        <ABadge
          v-if="advisoryCounts.needs_action > 0"
          class="ms-2"
          size="small"
          :color="advisorySeverity === 'error' ? undefined : 'var(--ant-color-warning)'"
          :count="advisoryCounts.needs_action"
        />
      </AButton>
      <AButton class="cert-refresh" :aria-label="$gettext('Reload')" :loading="loading" @click="refresh">
        <template #icon>
          <ReloadOutlined />
        </template>
      </AButton>
    </div>

    <ATable
      :columns="tableColumns"
      :data-source="rows"
      :loading="loading"
      :pagination="pagination"
      :scroll="isNarrow ? undefined : { x: 1000 }"
      row-key="id"
      size="middle"
    >
      <template #bodyCell="{ column, record }">
        <AFlex v-if="column.key === 'actions'" justify="flex-end" gap="small">
          <RetryCert
            v-if="!isReadOnly && (record as Cert).renewal_failed && isAcmeCert(record as Cert)"
            :cert="record as Cert"
            @retried="refresh"
          />
          <AButton type="link" size="small" @click="editCert(record as Cert)">
            {{ $gettext('Edit') }}
          </AButton>
          <ADropdown
            v-if="!isReadOnly && canReplaceOnTargets(record as Cert)"
            :menu="moreMenu(record as Cert)"
            :trigger="['click']"
            placement="bottomRight"
          >
            <AButton type="text" size="small" :aria-label="$gettext('More actions')">
              <template #icon>
                <EllipsisOutlined />
              </template>
            </AButton>
          </ADropdown>
        </AFlex>
      </template>
    </ATable>
    <WildcardCertificate
      ref="refWildcard"
      @issued="refresh"
    />
    <ReplaceOnTargets
      v-model:open="replaceOpen"
      :cert-id="replaceCertId"
      @replaced="refresh"
    />
    <CertAdvisoryGuide
      v-model:open="guideOpen"
      v-model:focus-cert-id="guideCertId"
      @changed="refresh"
    />
    <AModal
      v-model:open="discoveryVisible"
      :title="$gettext('Discover Certificates')"
      :ok-text="$gettext('Import selected')"
      :confirm-loading="discoveryImporting"
      :ok-button-props="{ disabled: selectedDiscoveryKeys.length === 0 }"
      width="900px"
      @ok="importSelectedDiscoveredCerts"
    >
      <div class="mb-4 flex justify-end">
        <AButton
          :loading="discoveryLoading"
          @click="scanDiscoveredCertificates"
        >
          {{ $gettext('Scan') }}
        </AButton>
      </div>
      <ATable
        :columns="discoveryColumns"
        :data-source="discoveryCandidates"
        :loading="discoveryLoading"
        :row-key="discoveryRowKey"
        :row-selection="discoveryRowSelection"
        :pagination="false"
        size="small"
      />
    </AModal>
  </ACard>
</template>

<style lang="less" scoped>
.cert-toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 12px;
  margin-bottom: 16px;
}

.cert-search {
  width: 260px;
  max-width: 100%;
}

.cert-filter {
  max-width: 100%;
  overflow-x: auto;
}

.cert-filter-count {
  margin-inline-start: 4px;
  color: var(--ant-color-text-tertiary);
}

.cert-guide-entry {
  margin-inline-start: auto;
}

.cert-guide-entry + .cert-refresh {
  margin-inline-start: 0;
}

.cert-refresh {
  margin-inline-start: auto;
}

:deep(.cert-advisory-mark) {
  display: inline-flex;
  font-size: 14px;
  cursor: pointer;
}

.cert-muted {
  color: var(--ant-color-text-quaternary);
}

:deep(.cert-name) {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px 6px;
  min-width: 0;
}

:deep(.cert-domains) {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}

:deep(.cert-state) {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

:deep(.cert-state-dot) {
  width: 8px;
  height: 8px;
  border-radius: 50%;
  background: currentColor;
}

@media (max-width: 600px) {
  .certificate-action-label {
    display: none;
  }

  .cert-search {
    width: 100%;
  }
}

:deep(.cert-narrow-meta) {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 4px 12px;
  margin-top: 2px;
  font-size: 12px;
}

:deep(.cert-narrow-expiry) {
  color: var(--ant-color-text-tertiary);
}
</style>
