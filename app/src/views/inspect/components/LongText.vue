<script setup lang="ts">
const props = withDefaults(defineProps<{
  text: string | undefined
  /** Characters shown before "Show more". */
  max?: number
}>(), {
  max: 120,
})

const isExpanded = ref(false)
const isLong = computed(() => (props.text ?? '').length > props.max)
const shown = computed(() => !isLong.value || isExpanded.value
  ? props.text ?? ''
  : `${(props.text ?? '').slice(0, props.max)}…`)
</script>

<template>
  <span class="break-all">
    {{ shown }}
    <AButton
      v-if="isLong"
      type="link"
      size="small"
      class="h-auto p-0 text-xs"
      @click.stop="isExpanded = !isExpanded"
    >
      {{ isExpanded ? $gettext('Show less') : $gettext('Show more') }}
    </AButton>
  </span>
</template>
