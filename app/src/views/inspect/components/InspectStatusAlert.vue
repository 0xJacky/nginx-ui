<script setup lang="ts">
import type { InspectStatus } from '@/api/inspect'
import { formatCount } from '../labels'

const props = defineProps<{
  status: InspectStatus | null
  /** Tells about lost requests, for the pages that show sums. */
  showLosses?: boolean
}>()

/** The one condition worth telling, most blocking first. */
const notice = computed(() => {
  const status = props.status
  if (!status)
    return null
  if (!status.enabled) {
    return {
      type: 'info' as const,
      title: $gettext('Traffic inspection is turned off'),
      description: $gettext('Turn it on in the preferences. Nginx then sends every request of the sites you choose to Nginx UI, without writing log files.'),
      action: {
        label: $gettext('Open preferences'),
        to: {
          path: '/preference',
          query: { tab: 'inspect' },
        },
      },
    }
  }
  if (status.error) {
    return {
      type: 'error' as const,
      title: status.running
        ? $gettext('Requests could not be stored')
        : $gettext('Traffic inspection is not running'),
      description: status.error,
      action: {
        label: $gettext('Open preferences'),
        to: {
          path: '/preference',
          query: { tab: 'inspect' },
        },
      },
    }
  }
  // After a restart nothing was received yet, but there is data to show.
  if (status.running && status.receiver.received === 0 && !status.usage?.rollups) {
    return {
      type: 'info' as const,
      title: $gettext('No traffic received yet'),
      description: $gettext('Choose the sites and streams to inspect. Their requests appear here as soon as nginx serves them.'),
      action: {
        label: $gettext('Choose sites'),
        to: { path: '/intelligence/coverage' },
      },
    }
  }
  if (props.showLosses && status.receiver?.dropped) {
    return {
      type: 'warning' as const,
      title: $gettext('Some traffic was not counted'),
      description: $gettext('Nginx sent more than Nginx UI could read at times: %{n} requests since inspection started are missing from every figure. Your sites were not slowed down.', {
        n: formatCount(status.receiver.dropped),
      }),
      action: null,
    }
  }
  return null
})
</script>

<template>
  <AAlert
    v-if="notice"
    class="mb-4"
    show-icon
    :type="notice.type"
    :title="notice.title"
    :description="notice.description"
  >
    <template v-if="notice.action" #action>
      <RouterLink :to="notice.action.to">
        <AButton size="small">
          {{ notice.action.label }}
        </AButton>
      </RouterLink>
    </template>
  </AAlert>
</template>
