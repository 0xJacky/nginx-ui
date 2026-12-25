<script setup lang="ts">
import inspect from '@/api/inspect'

const props = withDefaults(defineProps<{
  /** Prefills the address or network. */
  cidr?: string
}>(), {
  cidr: '',
})

const emit = defineEmits<{
  added: []
}>()

const open = defineModel<boolean>('open', { default: false })

const { message } = useGlobalApp()

const cidr = ref('')
const reason = ref('')
const isSaving = ref(false)

watch(open, value => {
  if (!value)
    return
  cidr.value = props.cidr
  reason.value = ''
})

const canSave = computed(() => cidr.value.trim() !== '')

async function save() {
  if (!canSave.value)
    return
  isSaving.value = true
  try {
    const result = await inspect.addException({
      cidr: cidr.value.trim(),
      reason: reason.value.trim(),
    })
    message.success(result.removed
      ? $ngettext('Exception added, %{n} block inside it removed', 'Exception added, %{n} blocks inside it removed', result.removed, {
          n: String(result.removed),
        })
      : $gettext('Exception added'))
    open.value = false
    emit('added')
  }
  catch {
    // The request layer shows the error.
  }
  finally {
    isSaving.value = false
  }
}
</script>

<template>
  <AModal
    v-model:open="open"
    :title="$gettext('Add exception')"
    :confirm-loading="isSaving"
    :ok-button-props="{ disabled: !canSave }"
    :ok-text="$gettext('Add')"
    destroy-on-hidden
    @ok="save"
  >
    <AForm layout="vertical">
      <AFormItem
        :label="$gettext('Address or network')"
        required
        :help="$gettext('Never blocked, also inside a blocked network or country. Blocks inside it are removed.')"
      >
        <AInput v-model:value="cidr" placeholder="203.0.113.7 or 203.0.113.0/24" @press-enter="save" />
      </AFormItem>
      <AFormItem :label="$gettext('Reason')">
        <AInput v-model:value="reason" :maxlength="255" @press-enter="save" />
      </AFormItem>
    </AForm>
  </AModal>
</template>
