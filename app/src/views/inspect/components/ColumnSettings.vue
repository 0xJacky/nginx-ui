<script setup lang="ts">
import type { ColumnChoice } from '../composables/useInspectTable'
import { ArrowDownOutlined, ArrowUpOutlined, SettingOutlined } from '@antdv-next/icons'
import { useTimeFormat } from '../composables/useTimeFormat'

withDefaults(defineProps<{
  choices: ColumnChoice[]
  /** Offers the time format, for a table with a time column. */
  showTimeFormat?: boolean
}>(), {
  showTimeFormat: true,
})

const emit = defineEmits<{
  visible: [key: string, visible: boolean]
  move: [key: string, step: -1 | 1]
  reset: []
}>()

const { timeFormat, dateFormat, options, dateOptions } = useTimeFormat()
</script>

<template>
  <APopover trigger="click" placement="bottomRight">
    <template #content>
      <div class="w-72">
        <template v-if="showTimeFormat">
          <div class="mb-1 text-xs text-gray-500 dark:text-gray-400">
            {{ $gettext('Time format') }}
          </div>
          <ASelect v-model:value="timeFormat" :options="options" size="small" class="mb-3 w-full" />
          <div class="mb-1 text-xs text-gray-500 dark:text-gray-400">
            {{ $gettext('Date format') }}
          </div>
          <ASelect v-model:value="dateFormat" :options="dateOptions" size="small" class="mb-3 w-full" />
        </template>
        <div class="mb-1 text-xs text-gray-500 dark:text-gray-400">
          {{ $gettext('Columns') }}
        </div>
        <ul class="m-0 max-h-96 list-none overflow-auto p-0">
          <li v-for="(choice, index) in choices" :key="choice.key" class="flex items-center gap-1 py-0.5">
            <ACheckbox
              :checked="choice.visible"
              :disabled="choice.fixed"
              class="min-w-0 flex-1"
              @change="(e: { target: { checked: boolean } }) => emit('visible', choice.key, e.target.checked)"
            >
              <span class="truncate">{{ choice.title }}</span>
            </ACheckbox>
            <AButton
              type="text"
              size="small"
              :disabled="index === 0"
              :aria-label="$gettext('Move left')"
              @click="emit('move', choice.key, -1)"
            >
              <template #icon>
                <ArrowUpOutlined />
              </template>
            </AButton>
            <AButton
              type="text"
              size="small"
              :disabled="index === choices.length - 1"
              :aria-label="$gettext('Move right')"
              @click="emit('move', choice.key, 1)"
            >
              <template #icon>
                <ArrowDownOutlined />
              </template>
            </AButton>
          </li>
        </ul>
        <div class="mt-2 flex items-center justify-between gap-2">
          <span class="text-xs text-gray-500 dark:text-gray-400">{{ $gettext('Drag a header edge to resize.') }}</span>
          <AButton size="small" @click="emit('reset')">
            {{ $gettext('Reset') }}
          </AButton>
        </div>
      </div>
    </template>
    <AButton size="small" :aria-label="$gettext('Table settings')">
      <template #icon>
        <SettingOutlined />
      </template>
    </AButton>
  </APopover>
</template>
