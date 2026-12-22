<script setup lang="ts">
import { LockOutlined, UnlockOutlined } from '@antdv-next/icons'
import { useBasicAuthStore } from './store'

const props = defineProps<{
  serverIdx: number
  locationIdx: number
}>()

const store = useBasicAuthStore()

const server = computed(() => store.servers[props.serverIdx])
const state = computed(() => server.value?.locations[props.locationIdx])
const isProtected = computed(() => state.value?.mode === 'file')
// An open location is only worth a tag when its server asks for a password.
const isOpened = computed(() => state.value?.mode === 'off' && server.value?.mode === 'file')
</script>

<template>
  <ATag
    v-if="isProtected || isOpened"
    :color="isProtected ? 'green' : 'orange'"
    class="ml-2"
    :bordered="false"
  >
    <template #icon>
      <LockOutlined v-if="isProtected" />
      <UnlockOutlined v-else />
    </template>
    {{ isProtected ? store.fileName(state?.slug) : $gettext('No password') }}
  </ATag>
</template>
