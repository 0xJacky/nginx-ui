<script setup lang="ts">
import type { MonitorTarget } from '@/api/site_navigation'
import { isMonitorURL } from '../siteMonitor'

const target = defineModel<MonitorTarget>({ required: true })

const isInvalid = computed(() => target.value.url.trim() !== '' && !isMonitorURL(target.value.url))
</script>

<template>
  <AFormItem :label="$gettext('Monitor Name')">
    <AInput
      v-model:value="target.name"
      data-testid="site-monitor-name"
      :maxlength="100"
      :placeholder="$gettext('Defaults to the host of the URL')"
    />
  </AFormItem>
  <AFormItem
    required
    :label="$gettext('Monitor URL')"
    :validate-status="isInvalid ? 'error' : undefined"
    :help="$gettext('Absolute http, https, grpc or grpcs URL, without user information or a fragment.')"
  >
    <AInput
      v-model:value="target.url"
      data-testid="site-monitor-url"
      placeholder="https://status.example.com/health"
    />
  </AFormItem>
</template>
