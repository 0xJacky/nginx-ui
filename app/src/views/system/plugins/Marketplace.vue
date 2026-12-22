<script setup lang="ts">
import type { SelectProps } from 'antdv-next'
import type { PluginInfo } from '@/api/plugin'
import type { CatalogEntry, CatalogSource } from '@/api/plugin_marketplace'
import { ArrowUpOutlined, DisconnectOutlined, ReloadOutlined, SafetyCertificateOutlined, SearchOutlined, SettingOutlined, StopOutlined } from '@antdv-next/icons'
import { refDebounced } from '@vueuse/core'
import { catalogEntryName, getMarketplaceList } from '@/api/plugin_marketplace'
import { useMarketplaceConsent } from '@/composables/useMarketplaceConsent'
import { useReadOnly } from '@/composables/useReadOnly'
import gettext from '@/gettext'
import { getErrorMessage } from '@/lib/http'
import { marketplaceConsentView, mayLoadMarketplace } from '@/lib/plugin/marketplaceConsent'
import { usePluginLoader } from '@/plugin'
import { categoryLabel, sortCategories } from './categories'
import { usePluginInventory } from './inventory'
import InstallConfirmModal from './marketplace/InstallConfirmModal.vue'
import PluginCard from './marketplace/PluginCard.vue'
import PluginDetailDrawer from './marketplace/PluginDetailDrawer.vue'
import { rememberSources, useSourceName } from './marketplace/sources'
import SourcesModal from './marketplace/SourcesModal.vue'
import { findSingleUpdateEntry } from './updates'

const { isReadOnly } = useReadOnly()

const updatesOnly = defineModel<boolean>('updatesOnly', { default: false })

const route = useRoute()
const router = useRouter()
const { message } = useGlobalApp()
const inventory = usePluginInventory()
const pluginLoader = usePluginLoader()
const consent = useMarketplaceConsent()

// The catalog is only asked for once the node may send marketplace requests:
// a new installation waits for an administrator, and a node whose
// marketplace is off stays quiet.
const consentView = computed(() => marketplaceConsentView(consent.status.value))
const isBlocked = computed(() => !mayLoadMarketplace(consent.status.value))

const loading = ref(false)
const error = ref('')
const entries = ref<CatalogEntry[]>([])
const sources = ref<CatalogSource[]>([])
const sourceName = useSourceName()

const keyword = ref('')
const debouncedKeyword = refDebounced(keyword, 300)
const category = ref<string>()
const source = ref<string>()

const detailOpen = ref(false)
const installOpen = ref(false)
const sourcesOpen = ref(false)
const selected = ref<CatalogEntry>()
// A version picked in the details, empty for the newest one.
const selectedVersion = ref<string>()

const categoryOptions = computed<SelectProps['options']>(() => {
  const seen = entries.value.flatMap(entry => entry.categories ?? [])
  return sortCategories(seen).map(item => ({
    value: item,
    label: categoryLabel(item),
  }))
})

const sourceOptions = computed<SelectProps['options']>(() =>
  sources.value.map(item => ({
    value: item.url,
    label: sourceName(item.url),
  })))

const updateCount = computed(() => inventory.updates.value.length)
const singleUpdateEntry = computed(() => findSingleUpdateEntry(inventory.updates.value, entries.value, inventory.catalog.value))

const scopeOptions = computed(() => [
  {
    value: 'all',
    label: $gettext('All plugins'),
  },
  {
    value: 'updates',
    label: $gettext('Updates'),
  },
])

const scope = computed({
  get: () => (updatesOnly.value ? 'updates' : 'all'),
  set: (value: string) => {
    updatesOnly.value = value === 'updates'
  },
})

const visibleEntries = computed(() => {
  if (!updatesOnly.value)
    return entries.value
  return entries.value.filter(entry => entry.update_available)
})

const emptyText = computed(() => {
  if (updatesOnly.value)
    return $gettext('Every installed plugin is up to date')
  if (keyword.value || category.value || source.value)
    return $gettext('No plugins match your search')
  return $gettext('The catalog is empty')
})

async function load(refresh = false) {
  if (isBlocked.value) {
    entries.value = []
    error.value = ''
    return
  }
  loading.value = true
  error.value = ''
  try {
    const response = await getMarketplaceList({
      keyword: debouncedKeyword.value,
      category: category.value,
      source: source.value,
      refresh,
    })
    entries.value = response.plugins
    sources.value = response.sources
    rememberSources(response.sources)
  }
  catch (e) {
    entries.value = []
    error.value = getErrorMessage(e, $gettext('Failed to load the plugin marketplace'))
  }
  finally {
    loading.value = false
  }
}

async function refreshAll(refresh = false) {
  if (isBlocked.value) {
    await load()
    return
  }
  if (!refresh) {
    await Promise.all([
      load(),
      inventory.reloadUpdates(),
    ])
    return
  }
  // The updates and the installed tab read the catalog this refresh fetched.
  await load(true)
  await Promise.all([
    inventory.reloadUpdates(),
    inventory.reloadCatalog(),
  ])
}

function openDetail(entry: CatalogEntry) {
  selected.value = entry
  selectedVersion.value = undefined
  detailOpen.value = true
}

function openInstall(entry: CatalogEntry, version?: string) {
  selected.value = entry
  selectedVersion.value = version
  detailOpen.value = false
  installOpen.value = true
}

// The installed tab and the counters see the new plugin right away.
async function onInstalled(info: PluginInfo) {
  await pluginLoader.unload(info.id, { forget: true })
  await Promise.all([
    refreshAll(false),
    inventory.reload(true),
    inventory.reloadCatalog(),
  ])
  await pluginLoader.unloadDisabled(inventory.plugins.value)
  await pluginLoader.loadNew()
}

function onSourcesSaved() {
  message.success($gettext('Reloading the catalog'))
  void refreshAll(true)
}

// A link may point at one catalog entry, for example the notice on the log
// pages. The entry opens once the catalog is there and the link is spent.
watch([
  entries,
  () => route.query.catalog,
], ([list, id]) => {
  if (typeof id !== 'string' || list.length === 0)
    return

  const { catalog: _catalog, ...rest } = route.query
  router.replace({ query: rest })

  const entry = list.find(item => item.id === id)
  if (entry)
    openDetail(entry)
}, { immediate: true })

watch([debouncedKeyword, category, source], () => load())

// The answer can change while the page is open, from the dialog or from the
// preferences, so the catalog follows it.
const isReady = ref(false)

// The inventory reloads the update check and its own catalog copy.
watch(() => consent.status.value?.allowed, (allowed, previous) => {
  if (!isReady.value || allowed === previous)
    return
  void load()
})

onMounted(async () => {
  await consent.refresh()
  isReady.value = true
  await refreshAll()
})
</script>

<template>
  <div>
    <div class="marketplace-toolbar">
      <AInput
        v-model:value="keyword"
        class="marketplace-search"
        :placeholder="$gettext('Search the marketplace')"
        allow-clear
      >
        <template #prefix>
          <SearchOutlined class="text-gray-400" />
        </template>
      </AInput>

      <ASelect
        v-model:value="category"
        class="marketplace-select"
        :options="categoryOptions"
        :placeholder="$gettext('All categories')"
        allow-clear
      />

      <ASelect
        v-if="sourceOptions && sourceOptions.length > 1"
        v-model:value="source"
        class="marketplace-select"
        :options="sourceOptions"
        :placeholder="$gettext('All sources')"
        allow-clear
      />

      <ASegmented v-model:value="scope" :options="scopeOptions">
        <template #labelRender="option">
          <span class="scope-label">
            {{ option.label }}
            <span v-if="option.value === 'updates' && updateCount > 0" class="scope-count">{{ updateCount }}</span>
          </span>
        </template>
      </ASegmented>

      <div class="ml-auto flex flex-wrap gap-2">
        <!-- Refreshing and checking the sources both read the catalogs. -->
        <AButton :loading="loading" :disabled="isReadOnly || isBlocked" @click="refreshAll(true)">
          <template #icon>
            <ReloadOutlined />
          </template>
          {{ $gettext('Refresh') }}
        </AButton>
        <AButton :disabled="isReadOnly || isBlocked" @click="sourcesOpen = true">
          <template #icon>
            <SettingOutlined />
          </template>
          {{ $gettext('Sources') }}
        </AButton>
      </div>
    </div>

    <div v-if="updateCount > 0 && !updatesOnly" class="updates-banner">
      <span class="updates-banner-icon">
        <ArrowUpOutlined />
      </span>
      <div class="updates-banner-body">
        <span class="updates-banner-text">
          {{ $ngettext('%{count} installed plugin has a newer release.', '%{count} installed plugins have a newer release.', updateCount, { count: String(updateCount) }) }}
        </span>
        <span v-if="singleUpdateEntry?.installed_version && singleUpdateEntry.installable_release" class="updates-banner-meta">
          <span>{{ catalogEntryName(singleUpdateEntry, gettext.current) }}</span>
          <span class="updates-banner-version">v{{ singleUpdateEntry.installed_version }} → v{{ singleUpdateEntry.installable_release.version }}</span>
        </span>
      </div>
      <div class="updates-banner-actions">
        <template v-if="singleUpdateEntry">
          <AButton size="small" @click="openDetail(singleUpdateEntry)">
            {{ $gettext('Release notes') }}
          </AButton>
          <AButton size="small" type="primary" @click="openInstall(singleUpdateEntry)">
            <template #icon>
              <ArrowUpOutlined />
            </template>
            {{ $gettext('Update') }}
          </AButton>
        </template>
        <AButton v-else size="small" type="primary" @click="updatesOnly = true">
          {{ $gettext('Show updates') }}
        </AButton>
      </div>
    </div>

    <ASpin :spinning="loading">
      <div v-if="consentView === 'prompt'" class="marketplace-unavailable" data-testid="marketplace-needs-consent">
        <span class="marketplace-unavailable-icon is-info">
          <SafetyCertificateOutlined />
        </span>
        <h3 class="marketplace-unavailable-title">
          {{ $gettext('The marketplace waits for your permission') }}
        </h3>
        <p class="marketplace-unavailable-text">
          {{ $gettext('Loading the catalog sends requests to the internet. Nothing is sent until an administrator has read what they are and allowed them.') }}
        </p>
        <AButton type="primary" @click="consent.review()">
          {{ $gettext('Review and decide') }}
        </AButton>
      </div>

      <div v-else-if="consentView === 'off'" class="marketplace-unavailable" data-testid="marketplace-off">
        <span class="marketplace-unavailable-icon is-muted">
          <StopOutlined />
        </span>
        <h3 class="marketplace-unavailable-title">
          {{ $gettext('The marketplace is turned off') }}
        </h3>
        <p class="marketplace-unavailable-text">
          {{ $gettext('No request is sent to the plugin catalogs. Plugins install from uploaded files and from the offline packages directory.') }}
        </p>
        <AButton @click="consent.review()">
          {{ $gettext('Review and decide') }}
        </AButton>
      </div>

      <div v-else-if="error" class="marketplace-unavailable">
        <span class="marketplace-unavailable-icon">
          <DisconnectOutlined />
        </span>
        <h3 class="marketplace-unavailable-title">
          {{ $gettext('The marketplace is unavailable') }}
        </h3>
        <p class="marketplace-unavailable-text">
          {{ error }}
        </p>
        <div class="flex flex-wrap justify-center gap-2">
          <AButton type="primary" :loading="loading" @click="refreshAll(true)">
            <template #icon>
              <ReloadOutlined />
            </template>
            {{ $gettext('Retry') }}
          </AButton>
          <AButton @click="sourcesOpen = true">
            <template #icon>
              <SettingOutlined />
            </template>
            {{ $gettext('Sources') }}
          </AButton>
        </div>
      </div>

      <div v-else-if="visibleEntries.length > 0" class="plugin-card-grid">
        <PluginCard
          v-for="entry in visibleEntries"
          :key="`${entry.source}:${entry.id}`"
          :entry="entry"
          @detail="openDetail"
          @install="openInstall"
        />
      </div>
      <AEmpty
        v-else-if="!loading"
        class="py-8"
        :description="emptyText"
      />
    </ASpin>

    <PluginDetailDrawer
      v-model:open="detailOpen"
      :entry="selected"
      @install="openInstall"
    />
    <InstallConfirmModal
      v-model:open="installOpen"
      :entry="selected"
      :version="selectedVersion"
      @installed="onInstalled"
    />
    <SourcesModal v-model:open="sourcesOpen" @saved="onSourcesSaved" />
  </div>
</template>

<style lang="less" scoped>
@import './plugin-card.less';

.marketplace-toolbar {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 12px;
  margin-bottom: 16px;
}

.marketplace-search {
  width: 100%;
  max-width: 280px;
}

.marketplace-select {
  width: 100%;
  max-width: 180px;
  min-width: 140px;
}

.scope-label {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}

.scope-count {
  padding: 0 6px;
  font-size: 11px;
  font-variant-numeric: tabular-nums;
  font-weight: 600;
  line-height: 16px;
  color: var(--ant-color-text-light-solid, #fff);
  background: var(--ant-color-primary);
  border-radius: 999px;
}

.marketplace-unavailable {
  display: flex;
  flex-direction: column;
  align-items: center;
  padding: 48px 16px;
  text-align: center;
  border: 1px dashed var(--ant-color-border);
  border-radius: var(--ant-border-radius-lg);
}

.marketplace-unavailable-icon {
  display: inline-flex;
  align-items: center;
  justify-content: center;
  width: 56px;
  height: 56px;
  margin-bottom: 16px;
  font-size: 26px;
  color: var(--ant-color-warning);
  background: var(--ant-color-warning-bg);
  border-radius: 16px;
}

.marketplace-unavailable-icon.is-info {
  color: var(--ant-color-primary);
  background: var(--ant-color-primary-bg);
}

.marketplace-unavailable-icon.is-muted {
  color: var(--ant-color-text-secondary);
  background: var(--ant-color-fill-secondary);
}

.marketplace-unavailable-title {
  margin: 0 0 6px;
  font-size: 16px;
  font-weight: 600;
}

.marketplace-unavailable-text {
  max-width: 480px;
  margin: 0 0 20px;
  color: var(--ant-color-text-secondary);
  word-break: break-word;
}
</style>
