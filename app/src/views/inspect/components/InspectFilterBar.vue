<script setup lang="ts">
import type { RangePreset } from '../composables/useInspectFilter'
import type { FilterField } from '../labels'
import type { InspectFilter, Severity } from '@/api/inspect'
import { ClearOutlined, ReloadOutlined } from '@antdv-next/icons'
import { bytesToSize } from '@/lib/helper'
import { RANGE_PRESETS } from '../composables/useInspectFilter'
import { fieldLabel, SEARCH_FIELDS, SEVERITIES, severityLabel } from '../labels'

const props = withDefaults(defineProps<{
  range: RangePreset
  active: { key: keyof InspectFilter, value: string }[]
  fields: InspectFilter
  loading?: boolean
  /** Hides the range for pages that show the present, such as live events. */
  hideRange?: boolean
}>(), {
  loading: false,
  hideRange: false,
})

const emit = defineEmits<{
  'update:range': [value: RangePreset]
  'set': [key: keyof InspectFilter, value: string | number | boolean | undefined]
  'reset': []
  'refresh': []
}>()

const searchField = ref<FilterField>('host')
const searchValue = ref('')

const rangeOptions = computed(() => Object.keys(RANGE_PRESETS).map(value => ({ label: value, value })))
const fieldOptions = computed(() => SEARCH_FIELDS.map(value => ({
  label: fieldLabel(value),
  value,
})))
const severityOptions = computed(() => [
  {
    label: $gettext('Any severity'),
    value: '',
  },
  ...SEVERITIES.map(value => ({ label: `≥ ${severityLabel(value)}`, value })),
])

function applySearch() {
  const value = searchValue.value.trim()
  if (!value)
    return
  emit('set', searchField.value, value)
  searchValue.value = ''
}

function chipLabel(key: keyof InspectFilter, value: string) {
  if (key === 'flagged')
    return fieldLabel(key)
  if (key === 'min_severity')
    return `${fieldLabel(key)}: ${severityLabel(value as Severity)}`
  if (key === 'min_bytes_received')
    return `${fieldLabel(key)}: ${bytesToSize(Number(value))}`
  return `${fieldLabel(key)}: ${value}`
}
</script>

<template>
  <div class="mb-4">
    <AFlex wrap gap="small" align="center">
      <ASegmented
        v-if="!hideRange"
        :value="props.range"
        :options="rangeOptions"
        :aria-label="$gettext('Time range')"
        @change="(value: string | number) => emit('update:range', value as RangePreset)"
      />
      <ASpaceCompact class="w-full md:w-90">
        <ASelect
          v-model:value="searchField"
          class="w-32 shrink-0"
          :options="fieldOptions"
          :aria-label="$gettext('Field to search')"
        />
        <AInputSearch
          v-model:value="searchValue"
          class="min-w-0 flex-1"
          :placeholder="$gettext('e.g. example.com, 5xx, /admin')"
          :aria-label="$gettext('Search value')"
          :enter-button="$gettext('Add')"
          @search="applySearch"
        />
      </ASpaceCompact>
      <ASelect
        class="w-36"
        :value="props.fields.min_severity ?? ''"
        :options="severityOptions"
        :aria-label="$gettext('Minimum Severity')"
        @change="(value: unknown) => emit('set', 'min_severity', (value as string) || undefined)"
      />
      <ACheckbox
        :checked="!!props.fields.flagged"
        @change="(e: { target: { checked: boolean } }) => emit('set', 'flagged', e.target.checked)"
      >
        {{ $gettext('With findings only') }}
      </ACheckbox>
      <div class="flex-1" />
      <AButton :disabled="!props.active.length" @click="emit('reset')">
        <template #icon>
          <ClearOutlined />
        </template>
        {{ $gettext('Reset filters') }}
      </AButton>
      <AButton :loading="props.loading" :aria-label="$gettext('Reload')" @click="emit('refresh')">
        <template #icon>
          <ReloadOutlined />
        </template>
      </AButton>
    </AFlex>

    <AFlex v-if="props.active.length" wrap gap="small" class="mt-3" align="center">
      <span class="text-xs text-gray-500 dark:text-gray-400">{{ $gettext('Filtered by') }}</span>
      <ATag
        v-for="item in props.active"
        :key="item.key"
        closable
        color="blue"
        class="max-w-full truncate"
        @close="emit('set', item.key, undefined)"
      >
        {{ chipLabel(item.key, item.value) }}
      </ATag>
    </AFlex>
  </div>
</template>
