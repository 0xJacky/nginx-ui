<script setup lang="ts">
import { statusColor, statusText } from '../labels'

defineProps<{
  status: number
}>()
</script>

<template>
  <span v-if="status" class="inline-flex min-w-0 items-center gap-1">
    <ATag :color="statusColor(status)" class="m-0">
      {{ status }}
    </ATag>
    <span v-if="statusText(status)" class="truncate text-xs text-gray-500 dark:text-gray-400">{{ statusText(status) }}</span>
  </span>
</template>
