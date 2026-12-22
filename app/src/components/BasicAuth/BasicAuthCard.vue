<script setup lang="ts">
import { useReadOnly } from '@/composables/useReadOnly'
import { fileOptions, OffValue, selectValue, toChange } from './options'
import { useBasicAuthStore } from './store'

const props = defineProps<{
  serverIdx: number
}>()

const { isReadOnly } = useReadOnly()
const store = useBasicAuthStore()
const { files, isApplying } = storeToRefs(store)

const state = computed(() => store.servers[props.serverIdx])
const isManual = computed(() => state.value?.mode === 'manual')

const options = computed(() => [
  {
    label: $gettext('No password'),
    value: OffValue,
  },
  ...fileOptions(files.value, state.value?.slug),
])

const hint = computed(() => {
  if (isManual.value)
    return $gettext('This server has auth_basic directives that were not written by Nginx UI. Remove them to choose a password file here.')
  if (state.value?.mode !== 'file')
    return $gettext('Visitors are not asked for a password.')
  return $gettext('Visitors have to sign in as a user of %{name}. Locations can inherit it, open up or use another file.', {
    name: store.fileName(state.value.slug),
  })
})

function onChange(selected: unknown) {
  if (typeof selected === 'string')
    store.apply(toChange(selected, props.serverIdx))
}
</script>

<template>
  <div v-if="!isReadOnly" class="mb-4">
    <AFlex align="center" justify="space-between" class="mb-2">
      <h3 class="mb-0!">
        {{ $gettext('Password Protection') }}
      </h3>
      <RouterLink to="/basic-auth">
        {{ $gettext('Manage password files') }}
      </RouterLink>
    </AFlex>

    <AFlex vertical gap="small">
      <ASelect
        class="w-full max-w-100"
        :value="selectValue(state)"
        :placeholder="isManual ? $gettext('Custom rules') : undefined"
        :options="options"
        :disabled="!state || isManual"
        :loading="isApplying"
        data-testid="server-basic-auth-select"
        @change="onChange"
      />
      <ATypographyText type="secondary" class="text-xs">
        {{ hint }}
      </ATypographyText>
    </AFlex>
  </div>
</template>
