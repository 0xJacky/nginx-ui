<script setup lang="ts">
import { fileOptions, InheritValue, OffValue, selectValue, toChange } from './options'
import { useBasicAuthStore } from './store'

const props = defineProps<{
  serverIdx: number
  locationIdx: number
}>()

const store = useBasicAuthStore()
const { files, isApplying } = storeToRefs(store)

const server = computed(() => store.servers[props.serverIdx])
const state = computed(() => server.value?.locations[props.locationIdx])
const isManual = computed(() => state.value?.mode === 'manual')
// The exception comes back while the server is protected, so only another
// password file can replace it.
const isACME = computed(() => state.value?.mode === 'acme')

const options = computed(() => [
  {
    label: $gettext('Inherit from server'),
    value: InheritValue,
    disabled: isACME.value,
  },
  {
    label: $gettext('No password'),
    value: OffValue,
  },
  ...fileOptions(files.value, state.value?.slug),
])

const effect = computed(() => {
  switch (state.value?.mode) {
    case 'manual':
      return $gettext('This location has auth_basic directives that were not written by Nginx UI.')
    case 'acme':
      return $gettext('Kept open so certificate renewals can reach the ACME challenge.')
    case 'off':
      return $gettext('Visitors are not asked for a password.')
    case 'file':
      return $gettext('Visitors have to sign in as a user of %{name}.', {
        name: store.fileName(state.value.slug),
      })
    default:
      return server.value?.mode === 'file'
        ? $gettext('Uses %{name} from the server.', {
            name: store.fileName(server.value.slug),
          })
        : $gettext('Same as the server.')
  }
})

function onChange(selected: unknown) {
  if (typeof selected === 'string')
    store.apply(toChange(selected, props.serverIdx, props.locationIdx))
}
</script>

<template>
  <AFormItem v-if="state" :label="$gettext('Password Protection')">
    <AFlex vertical gap="small">
      <ASelect
        class="w-full max-w-100"
        :value="selectValue(state)"
        :placeholder="isManual ? $gettext('Custom rules') : undefined"
        :options="options"
        :disabled="isManual"
        :loading="isApplying"
        data-testid="location-basic-auth-select"
        @change="onChange"
      />
      <ATypographyText type="secondary" class="text-xs">
        {{ effect }}
      </ATypographyText>
    </AFlex>
  </AFormItem>
</template>
