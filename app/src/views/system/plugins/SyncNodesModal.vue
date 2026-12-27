<script setup lang="ts">
import type { PluginInfo } from '@/api/plugin'
import type { PluginNodeResult } from '@/api/plugin_sync'
import { localizedPluginName } from '@/api/plugin'
import { syncPlugin } from '@/api/plugin_sync'
import NodeSelector from '@/components/NodeSelector'
import gettext from '@/gettext'
import { getErrorMessage } from '@/lib/http'
import { useNodeAvailabilityStore } from '@/pinia/moudule/nodeAvailability'
import { summarizeSync } from './syncResult'
import SyncResultList from './SyncResultList.vue'

const props = defineProps<{
  plugin?: PluginInfo
}>()

const emit = defineEmits<{
  synced: []
}>()

const open = defineModel<boolean>('open', { default: false })

const { message } = useGlobalApp()
const nodeStore = useNodeAvailabilityStore()

const name = computed(() => (props.plugin
  ? localizedPluginName(props.plugin, gettext.current)
  : ''))
const syncing = ref(false)
const nodeIds = ref<number[]>([])
const results = ref<PluginNodeResult[]>([])
// The nodes of the last run the server left out, because they are disabled or
// no longer exist.
const skippedIds = ref<number[]>([])

const policyNodeIds = computed(() => props.plugin?.sync_node_ids ?? [])

// A node whose state is unknown counts as enabled: the server decides then.
function isEnabled(id: number) {
  const node = nodeStore.findNode(id)
  return node
    ? node.enabled !== false
    : !nodeStore.hasLookedUpNodes
}

// Why this selection cannot be synced. The server takes an empty one as the
// nodes of the policy, which are all nodes only when the policy names none.
const blockedReason = computed(() => {
  if (nodeIds.value.length === 0) {
    return policyNodeIds.value.length > 0
      ? $gettext('Please select at least one node')
      : ''
  }
  return nodeIds.value.some(isEnabled)
    ? ''
    : $gettext('None of the selected nodes is enabled. Enable one of them or select another node.')
})

async function run() {
  const plugin = props.plugin
  if (!plugin)
    return

  const requestedIds = nodeIds.value
  syncing.value = true
  try {
    const response = await syncPlugin(plugin.id, requestedIds)
    results.value = response.results
    skippedIds.value = requestedIds.filter(id => !response.results.some(result => result.node_id === id))
    const { type, text } = summarizeSync(response.results)
    message[type](text)
    emit('synced')
  }
  catch (error) {
    message.error(getErrorMessage(error, $gettext('Failed to synchronize the plugin')))
  }
  finally {
    syncing.value = false
  }
}

watch(open, value => {
  if (!value)
    return

  // Start from the configured target set so a manual push matches the policy.
  nodeIds.value = [...policyNodeIds.value]
  results.value = []
  skippedIds.value = []
  // The selector stays mounted between two openings, so it does not notice a
  // node that was enabled or deleted meanwhile.
  nodeStore.lookUpNodes(nodeIds.value)
})
</script>

<template>
  <AModal
    v-model:open="open"
    :title="$gettext('Sync %{name} to nodes', { name })"
    :width="640"
    :ok-text="$gettext('Sync')"
    :cancel-text="$gettext('Close')"
    :ok-button-props="{ disabled: Boolean(blockedReason) }"
    :confirm-loading="syncing"
    @ok="run"
  >
    <p class="mb-2 text-gray-500">
      {{ policyNodeIds.length > 0
        ? $gettext('Disabled nodes are skipped.')
        : $gettext('Leave every node unchecked to sync to all child nodes.') }}
    </p>
    <NodeSelector v-model:target="nodeIds" hidden-local />

    <AAlert
      v-if="blockedReason"
      type="warning"
      show-icon
      class="mt-4"
      :title="blockedReason"
    />

    <SyncResultList
      v-if="results.length > 0 || skippedIds.length > 0"
      :results="results"
      :skipped-ids="skippedIds"
      class="mt-4"
    />
  </AModal>
</template>
