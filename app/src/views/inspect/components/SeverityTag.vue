<script setup lang="ts">
import type { Severity } from '@/api/inspect'
import { AlertOutlined, ExclamationCircleOutlined, InfoCircleOutlined, WarningOutlined } from '@antdv-next/icons'
import { severityColor, severityLabel, severityOfRank } from '../labels'

const props = defineProps<{
  /** A severity name, or the rank a stored row carries. */
  severity: Severity | number | ''
}>()

const name = computed(() => typeof props.severity === 'number'
  ? severityOfRank(props.severity)
  : props.severity)

// An icon goes with the color, so the severity never rests on color alone.
const icon = computed(() => {
  switch (name.value) {
    case 'critical':
      return AlertOutlined
    case 'high':
    case 'medium':
      return WarningOutlined
    case 'low':
      return ExclamationCircleOutlined
    default:
      return InfoCircleOutlined
  }
})
</script>

<template>
  <ATag v-if="name" :color="severityColor(name)">
    <component :is="icon" />
    {{ severityLabel(name) }}
  </ATag>
</template>
