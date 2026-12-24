<script setup lang="ts">
import { statusColor, statusDescription } from '../labels'

withDefaults(defineProps<{
  status: number
  /** Shows the code alone, for a table with a description column. */
  bare?: boolean
}>(), {
  bare: false,
})
</script>

<template>
  <span v-if="status" class="inline-flex min-w-0 items-center gap-1">
    <ATag :color="statusColor(status)" class="m-0">
      {{ status }}
    </ATag>
    <span v-if="!bare" class="truncate text-xs text-gray-500 dark:text-gray-400">{{ statusDescription(status) }}</span>
  </span>
</template>
