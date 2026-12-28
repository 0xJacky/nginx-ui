<script setup lang="ts">
import { useNodeAvailabilityStore } from '@/pinia/moudule/nodeAvailability'

const props = defineProps<{
  hiddenLocal?: boolean
  /**
   * Set it where the nodes are acted on right away instead of being stored as
   * sync targets: a selected node that is disabled is then not listed.
   */
  enabledOnly?: boolean
}>()

const target = defineModel<number[]>('target')
const map = defineModel<Record<number, string>>('map')

const nodeStore = useNodeAvailabilityStore()

// The checkbox group drops every value it has no checkbox for, so a selected
// node missing from the enabled ones needs a row to survive the next change.
const unlistedIds = computed(() => {
  if (props.enabledOnly)
    return []
  return [
    ...new Set(target.value),
  ].filter(id => id !== 0 && !nodeStore.getNodeStatus(id))
})

watch(() => unlistedIds.value.join(), () => {
  if (unlistedIds.value.length > 0)
    nodeStore.lookUpNodes(unlistedIds.value)
}, { immediate: true })

const rows = computed(() => [
  ...nodeStore.getAllNodes(),
  ...unlistedIds.value.map(id => ({
    ...nodeStore.findNode(id),
    id,
    name: nodeName(id),
  })),
])

function nodeName(id: number) {
  return nodeStore.findNode(id)?.name ?? `Node ${id}`
}

const value = computed({
  get() {
    return target.value
  },
  set(v: number[]) {
    const ids = v.filter(id => id !== 0)
    if (typeof map.value === 'object') {
      map.value = Object.fromEntries(ids.map(id => [
        id,
        nodeName(id),
      ]))
    }
    target.value = ids
  },
})

const noData = computed(() => {
  return props.hiddenLocal && !rows.value.length
})
</script>

<template>
  <ACheckboxGroup
    v-model:value="value"
    class="w-full"
    :class="{
      'justify-center': noData,
    }"
  >
    <ARow
      v-if="!noData"
      :gutter="[16, 16]"
    >
      <ACol v-if="!hiddenLocal">
        <ACheckbox :value="0">
          {{ $gettext('Local') }}
        </ACheckbox>
        <ATag color="green">
          {{ $gettext('Online') }}
        </ATag>
      </ACol>
      <ACol
        v-for="node in rows"
        :key="node.id"
      >
        <ACheckbox :value="node.id">
          {{ node.name }}
        </ACheckbox>
        <template v-if="nodeStore.findNode(node.id!)">
          <ATag
            v-if="node.enabled === false"
            color="orange"
          >
            {{ $gettext('Disabled') }}
          </ATag>
          <ATag
            v-else-if="node.status"
            color="green"
          >
            {{ $gettext('Online') }}
          </ATag>
          <ATag
            v-else
            color="error"
          >
            {{ $gettext('Offline') }}
          </ATag>
        </template>
        <ATag v-else-if="nodeStore.hasLookedUpNodes">
          {{ $gettext('Unavailable') }}
        </ATag>
      </ACol>
    </ARow>
    <AEmpty v-else />
  </ACheckboxGroup>
</template>

<style scoped lang="less">

</style>
