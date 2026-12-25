<script setup lang="ts">
import { CopyOutlined } from '@antdv-next/icons'

defineProps<{
  count: number
}>()

const emit = defineEmits<{
  copy: []
  clear: []
}>()
</script>

<template>
  <AFlex v-if="count" align="center" gap="small">
    <span class="text-xs text-gray-500 dark:text-gray-400">
      {{ $ngettext('%{n} selected', '%{n} selected', count, { n: String(count) }) }}
    </span>
    <AButton size="small" @click="emit('copy')">
      <template #icon>
        <CopyOutlined />
      </template>
      {{ $gettext('Copy as JSON') }}
    </AButton>
    <AButton size="small" type="link" @click="emit('clear')">
      {{ $gettext('Clear') }}
    </AButton>
  </AFlex>
</template>
