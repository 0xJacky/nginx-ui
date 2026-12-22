<script setup lang="ts">
import site from '@/api/site'
import { useReadOnly } from '@/composables/useReadOnly'

const props = defineProps<{
  name: string
  // Locks renaming, e.g. for a site managed by an ingress.
  disabled?: boolean
  // Sends the rename with the force flag.
  force?: boolean
}>()

const { isReadOnly } = useReadOnly()

const router = useRouter()
const { message } = useGlobalApp()

const modify = ref(false)
const buffer = ref('')
const loading = ref(false)

watch(() => props.name, v => {
  buffer.value = v
}, { immediate: true })

function clickModify() {
  modify.value = true
}

function save() {
  loading.value = true
  site.rename(props.name, buffer.value, props.force).then(async () => {
    modify.value = false
    message.success($gettext('Renamed successfully'))
    router.push({
      path: `/sites/${encodeURIComponent(buffer.value)}`,
    })
  }).finally(() => {
    loading.value = false
  })
}
</script>

<template>
  <div v-if="!modify" class="flex items-center">
    <div class="mr-2">
      {{ buffer }}
    </div>
    <div>
      <AButton
        type="link"
        size="small"
        :disabled="disabled || isReadOnly"
        @click="clickModify"
      >
        {{ $gettext('Rename') }}
      </AButton>
    </div>
  </div>
  <div v-else>
    <AInput v-model:value="buffer">
      <template #suffix>
        <AButton :disabled="buffer === name" type="link" size="small" :loading @click="save">
          {{ $gettext('Save') }}
        </AButton>
      </template>
    </AInput>
  </div>
</template>

<style scoped lang="less">

</style>
