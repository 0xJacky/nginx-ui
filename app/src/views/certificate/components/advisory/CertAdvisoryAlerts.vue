<script setup lang="ts">
import type { CertAdvisoryFinding } from '@/api/cert_advisory'
import gettext from '@/gettext'
import {
  advisoryDocsUrl,
  advisoryTitle,
  advisoryTodo,
  advisoryWhy,
  compareSeverity,
  findingStateLabel,
  findingTextParams,
} from '../../certAdvisory'
import AdvisoryActions from './AdvisoryActions.vue'
import AdvisoryFindingDetail from './AdvisoryFindingDetail.vue'

// The advisories of one certificate, shown at the top of its editor.

const props = defineProps<{
  advisories: CertAdvisoryFinding[]
}>()

const emit = defineEmits<{
  changed: []
}>()

const language = computed(() => gettext.current)

const items = computed(() => [...props.advisories]
  .sort((a, b) => compareSeverity(a.severity, b.severity))
  .map(finding => {
    const params = findingTextParams(finding, language.value)
    return {
      finding,
      key: `${finding.cert_id}:${finding.rule_id}`,
      title: advisoryTitle(finding.rule_id),
      why: advisoryWhy(finding.rule_id, params),
      todo: advisoryTodo(finding.rule_id, params),
      state: findingStateLabel(finding, language.value),
    }
  }))
</script>

<template>
  <AFlex vertical :gap="12">
    <AAlert
      v-for="item in items"
      :key="item.key"
      :type="item.finding.severity"
      show-icon
    >
      <template #title>
        <AFlex align="center" wrap :gap="8">
          <span class="font-medium">{{ item.title }}</span>
          <span class="advisory-alert-state">{{ item.state }}</span>
        </AFlex>
      </template>
      <template #description>
        <p class="mb-1 mt-0">
          {{ item.why }}
        </p>
        <p class="mb-2 mt-0">
          <span class="font-medium">{{ $gettext('What to do:') }}</span>
          {{ item.todo }}
        </p>
        <AdvisoryFindingDetail :finding="item.finding" class="mb-2" />
        <AFlex align="center" wrap gap="small">
          <AdvisoryActions :finding="item.finding" in-editor @changed="emit('changed')" />
          <a :href="advisoryDocsUrl(item.finding.rule_id, language)" target="_blank" rel="noopener noreferrer">
            {{ $gettext('Learn more') }}
          </a>
        </AFlex>
      </template>
    </AAlert>
  </AFlex>
</template>

<style scoped lang="less">
.advisory-alert-state {
  font-size: 12px;
  color: var(--ant-color-text-secondary);
}
</style>
