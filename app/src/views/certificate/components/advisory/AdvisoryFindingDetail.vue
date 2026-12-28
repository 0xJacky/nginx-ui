<script setup lang="ts">
import type { CertAdvisoryFinding } from '@/api/cert_advisory'
import ConfigUsage from '@/components/ConfigUsage'
import { toConfigUsages } from '../../certUsage'

// Facts of one finding that tell the user where to look, e.g. the
// configurations that use a certificate as a client certificate.

const props = defineProps<{
  finding: CertAdvisoryFinding
}>()

const details = computed(() => props.finding.details ?? {})

const usages = computed(() => toConfigUsages(details.value.used_by))

const usageSummary = computed(() => $ngettext(
  'Used as a client certificate by %{count} configuration',
  'Used as a client certificate by %{count} configurations',
  usages.value.length,
  {
    count: String(usages.value.length),
  },
))

const thresholdNote = computed(() => {
  const count = details.value.cert_ids?.length ?? 0
  return $ngettext(
    'The renewal threshold is %{threshold} days. It applies to %{count} Let\'s Encrypt certificate.',
    'The renewal threshold is %{threshold} days. It applies to %{count} Let\'s Encrypt certificates.',
    count,
    {
      threshold: String(details.value.threshold_days ?? '-'),
      count: String(count),
    },
  )
})

const affectedNote = computed(() => {
  const count = details.value.cert_ids?.length ?? 0
  return $ngettext(
    'It applies to %{count} Let\'s Encrypt certificate.',
    'It applies to %{count} Let\'s Encrypt certificates.',
    count,
    {
      count: String(count),
    },
  )
})
</script>

<template>
  <div v-if="finding.rule_id === 'client_auth_eku_removed'" class="advisory-detail">
    <div class="advisory-detail-label">
      {{ usageSummary }}
    </div>
    <ConfigUsage :usages="usages" :summary="usageSummary" />
    <div v-if="details.leaf_has_client_auth === true" class="advisory-detail-note">
      {{ $gettext('The current certificate still includes client authentication; renewed ones will not.') }}
    </div>
    <div v-else-if="details.leaf_has_client_auth === false" class="advisory-detail-note">
      {{ $gettext('The current certificate already has no client authentication.') }}
    </div>
  </div>

  <div v-else-if="finding.rule_id === 'validation_unavailable'" class="advisory-detail-note">
    <template v-if="details.reason === 'dns_provider_unavailable'">
      {{ $gettext('No enabled plugin provides the DNS provider %{provider}.', { provider: details.provider_code || '-' }) }}
    </template>
    <template v-else>
      {{ $gettext('The DNS credential of this certificate no longer exists.') }}
    </template>
  </div>

  <div v-else-if="finding.rule_id === 'renewal_interval_too_long'" class="advisory-detail-note">
    {{ thresholdNote }}
  </div>

  <div v-else-if="finding.rule_id === 'renew_after_issuance_too_short'" class="advisory-detail-note">
    {{ affectedNote }}
  </div>

  <div v-else-if="details.ca_dir && finding.rule_id === 'ca_discontinued'" class="advisory-detail-note">
    {{ $gettext('CA Dir') }}:
    <code class="advisory-detail-code">{{ details.ca_dir }}</code>
  </div>
</template>

<style scoped lang="less">
.advisory-detail {
  display: flex;
  flex-direction: column;
  gap: 4px;
  min-width: 0;
}

.advisory-detail-label,
.advisory-detail-note {
  font-size: 13px;
  color: var(--ant-color-text-secondary);
  overflow-wrap: anywhere;
}

.advisory-detail-code {
  font-size: 12px;
  overflow-wrap: anywhere;
}
</style>
