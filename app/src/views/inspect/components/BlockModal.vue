<script setup lang="ts">
import inspect from '@/api/inspect'

const props = withDefaults(defineProps<{
  /** Prefills the address or network. */
  cidr?: string
  /** Prefills the country, and starts on the country form. */
  country?: string
  /** Prefills the reason, such as the rule that fired. */
  reason?: string
  countryAvailable?: boolean
}>(), {
  cidr: '',
  country: '',
  reason: '',
  countryAvailable: true,
})

const emit = defineEmits<{
  blocked: []
}>()

const open = defineModel<boolean>('open', { default: false })

const { message } = useGlobalApp()

const target = ref<'network' | 'country'>('network')
const cidr = ref('')
const country = ref('')
const reason = ref('')
const minutes = ref(60)
const isSaving = ref(false)

const durationOptions = computed(() => [
  {
    label: $gettext('1 hour'),
    value: 60,
  },
  {
    label: $gettext('24 hours'),
    value: 24 * 60,
  },
  {
    label: $gettext('7 days'),
    value: 7 * 24 * 60,
  },
  {
    label: $gettext('30 days'),
    value: 30 * 24 * 60,
  },
  {
    label: $gettext('Until removed'),
    value: 0,
  },
])

watch(open, value => {
  if (!value)
    return
  target.value = props.country
    ? 'country'
    : 'network'
  cidr.value = props.cidr
  country.value = props.country
  reason.value = props.reason
  minutes.value = 60
})

const canSave = computed(() => target.value === 'network'
  ? cidr.value.trim() !== ''
  : /^[a-z]{2}$/i.test(country.value.trim()))

async function save() {
  if (!canSave.value)
    return
  isSaving.value = true
  try {
    await inspect.addBlock(target.value === 'network'
      ? {
          cidr: cidr.value.trim(),
          reason: reason.value.trim(),
          minutes: minutes.value,
        }
      : {
          country: country.value.trim().toUpperCase(),
          reason: reason.value.trim(),
          minutes: minutes.value,
        })
    message.success($gettext('Blocked'))
    open.value = false
    emit('blocked')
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
    :title="$gettext('Block')"
    :confirm-loading="isSaving"
    :ok-button-props="{ disabled: !canSave }"
    :ok-text="$gettext('Block')"
    destroy-on-hidden
    @ok="save"
  >
    <AForm layout="vertical">
      <AFormItem>
        <ARadioGroup v-model:value="target" button-style="solid">
          <ARadioButton value="network">
            {{ $gettext('Address or network') }}
          </ARadioButton>
          <ARadioButton value="country" :disabled="!countryAvailable">
            {{ $gettext('Country') }}
          </ARadioButton>
        </ARadioGroup>
        <div v-if="!countryAvailable" class="mt-1 text-xs text-gray-500 dark:text-gray-400">
          {{ $gettext('Blocking countries needs the GeoLite database, which can be downloaded in the preferences.') }}
        </div>
      </AFormItem>
      <AFormItem v-if="target === 'network'" :label="$gettext('Address or network')" required>
        <AInput v-model:value="cidr" placeholder="203.0.113.7 or 203.0.113.0/24" />
      </AFormItem>
      <AFormItem v-else :label="$gettext('Country code')" required :help="$gettext('Two letters, such as DE or US.')">
        <AInput v-model:value="country" :maxlength="2" class="w-24 uppercase" />
      </AFormItem>
      <AFormItem :label="$gettext('Duration')">
        <ASelect v-model:value="minutes" :options="durationOptions" />
      </AFormItem>
      <AFormItem :label="$gettext('Reason')">
        <AInput v-model:value="reason" :maxlength="255" />
      </AFormItem>
    </AForm>
  </AModal>
</template>
