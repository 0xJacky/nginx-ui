<script setup lang="ts">
import type { ApplyBlocklistSitesResult, BlocklistSource } from '@/api/blocklist'
import type { Site } from '@/api/site'
import { SearchOutlined } from '@antdv-next/icons'
import { applyBlocklistSites } from '@/api/blocklist'
import { DeployMode } from '@/api/namespace'
import site from '@/api/site'
import { ConfigStatus } from '@/constants'

const props = defineProps<{
  source: BlocklistSource | null
}>()

const emit = defineEmits<{
  applied: []
}>()

const open = defineModel<boolean>('open', { default: false })

const { message } = useGlobalApp()

const sites = ref<Site[]>([])
const isLoadingSites = ref(false)
const isApplying = ref(false)
const searchText = ref('')
const selectedNames = ref<string[]>([])
const initialNames = ref<Set<string>>(new Set())
const failures = ref<ApplyBlocklistSitesResult[]>([])

watch(open, async value => {
  if (!value || !props.source)
    return
  searchText.value = ''
  failures.value = []
  const used = props.source.used_by ?? []
  initialNames.value = new Set(used)
  selectedNames.value = [...used]
  await loadSites()
})

async function loadSites() {
  isLoadingSites.value = true
  try {
    const resp = await site.getList()
    sites.value = resp.data ?? []
  }
  catch {
    sites.value = []
  }
  finally {
    isLoadingSites.value = false
  }
}

function hasSyncTargets(item: Site): boolean {
  return (item.sync_node_ids?.length ?? 0) > 0 || (item.namespace?.sync_node_ids?.length ?? 0) > 0
}

function disabledReason(item: Site): string | null {
  if (item.managed_by)
    return $gettext('Managed by %{owner}', { owner: item.managed_by })
  if (item.namespace?.deploy_mode === DeployMode.Remote)
    return $gettext('Remote deploy sites cannot include local blocklist files')
  if (hasSyncTargets(item))
    return $gettext('Sites synced to cluster nodes cannot include local blocklist files')
  return null
}

function disabledBadge(item: Site): string {
  if (item.managed_by)
    return $gettext('Ingress')
  if (item.namespace?.deploy_mode === DeployMode.Remote)
    return $gettext('Remote')
  return $gettext('Synced')
}

const filteredSites = computed(() => {
  const query = searchText.value.trim().toLowerCase()
  if (!query)
    return sites.value
  return sites.value.filter(item =>
    item.name.toLowerCase().includes(query)
    || item.description?.toLowerCase().includes(query),
  )
})

const pendingAdd = computed(() =>
  selectedNames.value.filter(name => !initialNames.value.has(name)),
)

const pendingRemove = computed(() =>
  [...initialNames.value].filter(name => !selectedNames.value.includes(name)),
)

const hasChanges = computed(() =>
  pendingAdd.value.length > 0 || pendingRemove.value.length > 0,
)

function toggleSite(name: string, checked: boolean) {
  if (checked) {
    if (!selectedNames.value.includes(name))
      selectedNames.value = [...selectedNames.value, name]
  }
  else {
    selectedNames.value = selectedNames.value.filter(n => n !== name)
  }
}

function statusTagColor(status: Site['status']): string {
  switch (status) {
    case ConfigStatus.Enabled:
      return 'green'
    case ConfigStatus.Maintenance:
      return 'orange'
    default:
      return 'default'
  }
}

function statusLabel(status: Site['status']): string {
  switch (status) {
    case ConfigStatus.Enabled:
      return $gettext('Enabled')
    case ConfigStatus.Maintenance:
      return $gettext('Maintenance')
    default:
      return $gettext('Disabled')
  }
}

async function handleApply() {
  if (!props.source?.id || !hasChanges.value)
    return
  isApplying.value = true
  failures.value = []
  try {
    const resp = await applyBlocklistSites(props.source.id, {
      add: pendingAdd.value,
      remove: pendingRemove.value,
    })
    failures.value = resp.results.filter(r => !r.success)
    const succeeded = resp.results.length - failures.value.length
    if (succeeded > 0) {
      message.success($ngettext(
        'Updated %{count} site',
        'Updated %{count} sites',
        succeeded,
        {
          count: String(succeeded),
        },
      ))
    }
    initialNames.value = new Set(resp.used_by)
    selectedNames.value = [...resp.used_by]
    emit('applied')
    if (failures.value.length === 0)
      open.value = false
  }
  catch {
    // The request layer displays the error.
  }
  finally {
    isApplying.value = false
  }
}
</script>

<template>
  <AModal
    v-model:open="open"
    :title="source ? $gettext('Apply %{name} to Sites', { name: source.name }) : $gettext('Apply to Sites')"
    :ok-text="$gettext('Apply')"
    :cancel-text="$gettext('Cancel')"
    :ok-button-props="{ disabled: !hasChanges || isLoadingSites }"
    :confirm-loading="isApplying"
    width="560px"
    @ok="handleApply"
  >
    <p class="mt-0 mb-3 text-gray-500 dark:text-gray-400">
      {{ $gettext('Select the sites that should include this blocklist in their server blocks. Each changed site is tested and Nginx is reloaded.') }}
    </p>

    <AAlert
      class="mb-3"
      type="info"
      show-icon
      :title="$gettext('The blocklist is placed ahead of the allow and deny rules of each server. A location with allow or deny rules or an access list of its own does not inherit them, so add the include to that location as well.')"
    />

    <AInput
      v-model:value="searchText"
      class="mb-3"
      :placeholder="$gettext('Search sites')"
      allow-clear
    >
      <template #prefix>
        <SearchOutlined />
      </template>
    </AInput>

    <ASpin :spinning="isLoadingSites">
      <div class="max-h-72 overflow-y-auto border border-gray-200 dark:border-gray-700 rounded-md divide-y divide-gray-100 dark:divide-gray-800">
        <div
          v-if="!isLoadingSites && filteredSites.length === 0"
          class="py-8 text-center text-gray-400 dark:text-gray-500"
        >
          {{ $gettext('No sites found') }}
        </div>
        <div
          v-for="item in filteredSites"
          :key="item.name"
          class="flex items-center justify-between gap-2 px-3 py-2 hover:bg-gray-50 dark:hover:bg-white/5"
        >
          <ATooltip :title="disabledReason(item) ?? undefined">
            <ACheckbox
              :checked="selectedNames.includes(item.name)"
              :disabled="disabledReason(item) !== null"
              @update:checked="(val: boolean) => toggleSite(item.name, val)"
            >
              <span class="font-mono text-sm">{{ item.name }}</span>
            </ACheckbox>
          </ATooltip>
          <div class="flex items-center gap-1.5 shrink-0">
            <ATag
              v-if="disabledReason(item)"
              color="warning"
              :bordered="false"
              class="m-0"
            >
              {{ disabledBadge(item) }}
            </ATag>
            <ATag
              :color="statusTagColor(item.status)"
              :bordered="false"
              class="m-0"
            >
              {{ statusLabel(item.status) }}
            </ATag>
          </div>
        </div>
      </div>
    </ASpin>

    <div
      v-if="hasChanges"
      class="mt-3 text-xs text-gray-500 dark:text-gray-400 flex flex-wrap gap-3"
    >
      <span v-if="pendingAdd.length > 0">
        {{ $ngettext('Add to %{count} site', 'Add to %{count} sites', pendingAdd.length, { count: String(pendingAdd.length) }) }}
      </span>
      <span v-if="pendingRemove.length > 0">
        {{ $ngettext('Remove from %{count} site', 'Remove from %{count} sites', pendingRemove.length, { count: String(pendingRemove.length) }) }}
      </span>
    </div>

    <AAlert
      v-if="failures.length > 0"
      class="mt-4"
      type="error"
      show-icon
      :title="$gettext('Some sites were not updated')"
    >
      <template #description>
        <ul class="pl-5 mb-0">
          <li v-for="f in failures" :key="f.name">
            {{ f.name }}: {{ f.error }}
          </li>
        </ul>
      </template>
    </AAlert>
  </AModal>
</template>
