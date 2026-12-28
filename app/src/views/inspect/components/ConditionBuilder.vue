<script setup lang="ts">
import type { Where, WhereField } from '../where'
import { DeleteOutlined, PlusOutlined } from '@antdv-next/icons'
import { useReadOnly } from '@/composables/useReadOnly'
import { compactWhere, emptyCondition, emptyGroup, NUMERIC_FIELDS, offeredFields, operatorLabel, operatorsOf, parseWhere, WHERE_FIELDS, whereFieldLabel } from '../where'

const props = defineProps<{
  /** The current `where` of the filter, as JSON. */
  value?: string
}>()

const emit = defineEmits<{
  /** The new `where` as JSON, or undefined to clear it. */
  apply: [value: string | undefined]
}>()

const { isReadOnly } = useReadOnly()

const open = defineModel<boolean>('open', { default: false })

const draft = ref<Where>({
  op: 'and',
  groups: [
    emptyGroup(),
  ],
})

// Each opening starts from the conditions in use.
watch(open, isOpen => {
  if (!isOpen)
    return
  const current = parseWhere(props.value)
  draft.value = current
    ? JSON.parse(JSON.stringify(current)) as Where
    : {
        op: 'and',
        groups: [
          emptyGroup(),
        ],
      }
})

const joinOptions = computed(() => [
  {
    label: $gettext('All (and)'),
    value: 'and',
  },
  {
    label: $gettext('Any (or)'),
    value: 'or',
  },
])

const fieldOptions = computed(() => offeredFields(WHERE_FIELDS, isReadOnly.value).map(f => ({
  label: whereFieldLabel(f),
  value: f,
})))

function operatorOptions(field: WhereField) {
  return operatorsOf(field).map(o => ({
    label: operatorLabel(o),
    value: o,
  }))
}

function onFieldChange(groupIndex: number, conditionIndex: number, field: WhereField) {
  const c = draft.value.groups[groupIndex].conditions[conditionIndex]
  c.field = field
  if (!operatorsOf(field).includes(c.operator))
    c.operator = 'eq'
}

function placeholder(field: WhereField, operator: string) {
  if (operator === 'in' || operator === 'not_in')
    return $gettext('Comma-separated values')
  if (field === 'status')
    return $gettext('e.g. 404 or 4xx')
  if (NUMERIC_FIELDS.includes(field))
    return $gettext('A number')
  return $gettext('Value')
}

function removeCondition(groupIndex: number, conditionIndex: number) {
  const group = draft.value.groups[groupIndex]
  group.conditions.splice(conditionIndex, 1)
  if (!group.conditions.length)
    draft.value.groups.splice(groupIndex, 1)
}

function apply() {
  const w = compactWhere(draft.value)
  emit('apply', w
    ? JSON.stringify(w)
    : undefined)
  open.value = false
}

function clear() {
  emit('apply', undefined)
  open.value = false
}
</script>

<template>
  <AModal
    v-model:open="open"
    :title="$gettext('Filter conditions')"
    width="760px"
    :ok-text="$gettext('Apply')"
    @ok="apply"
  >
    <AFlex align="center" gap="small" class="mb-3">
      <span>{{ $gettext('Match') }}</span>
      <ASegmented v-model:value="draft.op" :options="joinOptions" size="small" />
      <span class="text-gray-500 dark:text-gray-400">{{ $gettext('of these groups') }}</span>
    </AFlex>

    <div
      v-for="(group, gi) in draft.groups"
      :key="gi"
      class="mb-3 rounded-lg border border-gray-200 border-solid p-3 dark:border-gray-700"
    >
      <AFlex align="center" gap="small" class="mb-2">
        <span class="text-sm">{{ $gettext('Group %{n}: match', { n: String(gi + 1) }) }}</span>
        <ASegmented v-model:value="group.op" :options="joinOptions" size="small" />
        <div class="flex-1" />
        <AButton type="text" size="small" danger :aria-label="$gettext('Remove group')" @click="draft.groups.splice(gi, 1)">
          <template #icon>
            <DeleteOutlined />
          </template>
        </AButton>
      </AFlex>
      <AFlex v-for="(condition, ci) in group.conditions" :key="ci" wrap gap="small" align="center" class="mb-2">
        <ASelect
          :value="condition.field"
          :options="fieldOptions"
          class="w-44"
          show-search
          option-filter-prop="label"
          @change="(v: unknown) => onFieldChange(gi, ci, v as WhereField)"
        />
        <ASelect v-model:value="condition.operator" :options="operatorOptions(condition.field)" class="w-40" />
        <AInput v-model:value="condition.value" class="min-w-0 flex-1" :placeholder="placeholder(condition.field, condition.operator)" @press-enter="apply" />
        <AButton type="text" size="small" :aria-label="$gettext('Remove condition')" @click="removeCondition(gi, ci)">
          <template #icon>
            <DeleteOutlined />
          </template>
        </AButton>
      </AFlex>
      <AButton size="small" type="dashed" @click="group.conditions.push(emptyCondition())">
        <template #icon>
          <PlusOutlined />
        </template>
        {{ $gettext('Add condition') }}
      </AButton>
    </div>

    <AButton type="dashed" block @click="draft.groups.push(emptyGroup())">
      <template #icon>
        <PlusOutlined />
      </template>
      {{ $gettext('Add group') }}
    </AButton>

    <template #footer>
      <AFlex justify="space-between">
        <AButton danger :disabled="!value" @click="clear">
          {{ $gettext('Clear conditions') }}
        </AButton>
        <ASpace>
          <AButton @click="open = false">
            {{ $gettext('Cancel') }}
          </AButton>
          <AButton type="primary" @click="apply">
            {{ $gettext('Apply') }}
          </AButton>
        </ASpace>
      </AFlex>
    </template>
  </AModal>
</template>
