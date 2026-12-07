<script setup lang="ts">
import type { CertAdvisoriesResponse, CertAdvisoryFinding } from '@/api/cert_advisory'
import { ReloadOutlined } from '@antdv-next/icons'
import { useWindowSize } from '@vueuse/core'
import certAdvisory from '@/api/cert_advisory'
import gettext from '@/gettext'
import {
  advisoryDocsUrl,
  advisorySeverityLabel,
  advisoryTitle,
  advisoryTodo,
  advisoryWhy,
  certificateAuthorityLabel,
  findingStateLabel,
  findingTextParams,
  formatAdvisoryDate,
  groupFindings,
  ignoredEntries,
  ignoreScopeLabel,
} from '../../certAdvisory'
import AdvisoryActions from './AdvisoryActions.vue'
import AdvisoryFindingDetail from './AdvisoryFindingDetail.vue'

const emit = defineEmits<{
  /** Something was fixed, ignored or restored; counts elsewhere are stale. */
  changed: []
}>()

const open = defineModel<boolean>('open', { default: false })
/** Shows the findings of this certificate only. */
const focusCertId = defineModel<number | undefined>('focusCertId')

const { message } = useGlobalApp()

const { width: windowWidth } = useWindowSize()
// A phone gets the whole screen instead of an unusable sliver.
const drawerSize = computed(() => Math.min(720, windowWidth.value))

const language = computed(() => gettext.current)

const result = ref<CertAdvisoriesResponse>()
const loading = ref(false)
let loadSeq = 0

async function load() {
  const seq = ++loadSeq
  loading.value = true
  try {
    const r = await certAdvisory.get_list(true)
    if (seq === loadSeq)
      result.value = r
  }
  catch {
    // The request layer already shows the error.
  }
  finally {
    if (seq === loadSeq)
      loading.value = false
  }
}

watch(open, value => {
  if (value)
    void load()
}, { immediate: true })

function handleChanged() {
  void load()
  emit('changed')
}

const findings = computed(() => result.value?.findings ?? [])
const rules = computed(() => result.value?.rules ?? [])

const focusName = computed(() => {
  if (!focusCertId.value)
    return ''
  return findings.value.find(f => f.cert_id === focusCertId.value)?.cert_name || `#${focusCertId.value}`
})

const groups = computed(() => {
  const shown = focusCertId.value
    ? findings.value.filter(f => f.cert_id === focusCertId.value)
    : findings.value
  return groupFindings(shown, rules.value)
})

const ignored = computed(() => ignoredEntries(result.value?.ignores ?? [], findings.value))
const ignoredKeys = ref<string[]>([])

// The group text uses the dates of the rule; a node rule has one finding
// that carries the numbers of the next lifetime stage.
function groupText(group: (typeof groups.value)[number]) {
  const params = group.rule?.scope === 'node' && group.findings[0]
    ? findingTextParams(group.findings[0], language.value)
    : {
        date: formatAdvisoryDate(group.rule?.effective_from, language.value),
      }
  return {
    why: advisoryWhy(group.ruleId, params),
    todo: advisoryTodo(group.ruleId, params),
  }
}

function caDates(group: (typeof groups.value)[number]) {
  return (group.rule?.cas ?? []).map(change => ({
    ca: certificateAuthorityLabel(change.ca),
    date: formatAdvisoryDate(change.effective_from, language.value),
  }))
}

function stateColor(finding: CertAdvisoryFinding) {
  return finding.state === 'upcoming'
    ? 'default'
    : finding.severity
}

const restoringId = ref<number>()

async function restore(id: number) {
  restoringId.value = id
  try {
    await certAdvisory.remove_ignore(id)
    message.success($gettext('Advisory restored'))
    handleChanged()
  }
  catch {
    // The request layer already shows the error.
  }
  finally {
    restoringId.value = undefined
  }
}
</script>

<template>
  <ADrawer
    v-model:open="open"
    :size="drawerSize"
    placement="right"
    :title="$gettext('Certificate migration guide')"
  >
    <template #extra>
      <AButton :aria-label="$gettext('Reload')" :loading="loading" @click="load">
        <template #icon>
          <ReloadOutlined />
        </template>
      </AButton>
    </template>

    <ASpin :spinning="loading && !result">
      <p class="advisory-muted mt-0">
        {{ $gettext('Certificate authorities change their rules from time to time. The certificates below are affected; follow the steps so they keep renewing.') }}
      </p>

      <AAlert
        v-if="focusCertId"
        class="mb-4"
        type="info"
        show-icon
        :title="$gettext('Showing the advisories of %{name}', { name: focusName })"
      >
        <template #action>
          <AButton size="small" type="link" @click="focusCertId = undefined">
            {{ $gettext('Show all') }}
          </AButton>
        </template>
      </AAlert>

      <AFlex v-if="groups.length" vertical :gap="16">
        <ACard
          v-for="group in groups"
          :key="group.ruleId"
          size="small"
          :classes="{ extra: 'shrink-0 whitespace-nowrap ps-3' }"
        >
          <template #title>
            <AFlex align="center" wrap gap="small" class="advisory-group-title">
              <ATag class="m-0" :color="group.severity" variant="filled">
                {{ advisorySeverityLabel(group.severity) }}
              </ATag>
              <span>{{ advisoryTitle(group.ruleId) }}</span>
            </AFlex>
          </template>
          <template #extra>
            <a :href="advisoryDocsUrl(group.ruleId, language)" target="_blank" rel="noopener noreferrer">
              {{ $gettext('Learn more') }}
            </a>
          </template>

          <p class="mb-1 mt-0">
            {{ groupText(group).why }}
          </p>
          <p v-if="caDates(group).length" class="advisory-muted mb-1 mt-0">
            <span v-for="(item, index) in caDates(group)" :key="item.ca">
              <template v-if="index > 0"> · </template>{{ item.ca }}: {{ item.date }}
            </span>
          </p>
          <p class="mb-3 mt-0">
            <span class="font-medium">{{ $gettext('What to do:') }}</span>
            {{ groupText(group).todo }}
          </p>

          <div class="advisory-findings">
            <div
              v-for="finding in group.findings"
              :key="`${finding.cert_id}:${finding.rule_id}`"
              class="advisory-finding"
            >
              <div class="advisory-finding-main">
                <AFlex align="center" wrap gap="small">
                  <RouterLink v-if="finding.cert_id" :to="`/certificates/${finding.cert_id}`" class="advisory-cert-name">
                    {{ finding.cert_name || `#${finding.cert_id}` }}
                  </RouterLink>
                  <span v-else class="font-medium">{{ $gettext('This node') }}</span>
                  <ATag class="m-0" :color="stateColor(finding)" :bordered="false">
                    {{ findingStateLabel(finding, language) }}
                  </ATag>
                </AFlex>
                <AdvisoryFindingDetail :finding="finding" class="mt-1" />
              </div>
              <AdvisoryActions :finding="finding" @changed="handleChanged" />
            </div>
          </div>
        </ACard>
      </AFlex>

      <AEmpty
        v-else-if="result"
        class="my-8"
        :description="focusCertId
          ? $gettext('This certificate needs no action')
          : $gettext('No certificate needs action')"
      />

      <ACollapse
        v-if="ignored.length"
        v-model:active-key="ignoredKeys"
        class="mt-4"
        ghost
        :items="[{ key: 'ignored', label: $gettext('Ignored (%{count})', { count: String(ignored.length) }) }]"
      >
        <template #contentRender>
          <div class="advisory-findings">
            <div
              v-for="entry in ignored"
              :key="entry.ignore.id"
              class="advisory-finding"
            >
              <div class="advisory-finding-main">
                <AFlex align="center" wrap gap="small">
                  <span class="font-medium">
                    {{ entry.scope === 'certificate' ? $gettext('Every advisory') : advisoryTitle(entry.ignore.rule_id) }}
                  </span>
                  <RouterLink v-if="entry.ignore.cert_id" :to="`/certificates/${entry.ignore.cert_id}`">
                    {{ entry.certName }}
                  </RouterLink>
                </AFlex>
                <div class="advisory-muted text-sm">
                  {{ ignoreScopeLabel(entry.scope) }}
                  · {{ $gettext('Ignored on %{date}', { date: formatAdvisoryDate(entry.ignore.created_at, language) }) }}
                  <template v-if="entry.findings.length">
                    · {{ $ngettext('Hides %{count} advisory', 'Hides %{count} advisories', entry.findings.length, { count: String(entry.findings.length) }) }}
                  </template>
                </div>
                <div v-if="entry.ignore.reason" class="advisory-reason text-sm">
                  {{ $gettext('Reason') }}: {{ entry.ignore.reason }}
                </div>
              </div>
              <AButton
                size="small"
                :loading="restoringId === entry.ignore.id"
                @click="restore(entry.ignore.id)"
              >
                {{ $gettext('Restore') }}
              </AButton>
            </div>
          </div>
        </template>
      </ACollapse>
    </ASpin>
  </ADrawer>
</template>

<style scoped lang="less">
.advisory-muted {
  color: var(--ant-color-text-secondary);
}

.advisory-group-title {
  white-space: normal;
  line-height: 1.5;
  padding: 4px 0;
}

.advisory-findings {
  border-top: 1px solid var(--ant-color-split);
}

.advisory-finding {
  display: flex;
  flex-wrap: wrap;
  align-items: flex-start;
  justify-content: space-between;
  gap: 8px 16px;
  padding: 10px 0;

  & + & {
    border-top: 1px solid var(--ant-color-split);
  }

  &:last-child {
    padding-bottom: 0;
  }
}

.advisory-finding-main {
  flex: 1 1 240px;
  min-width: 0;
}

.advisory-cert-name {
  font-weight: 500;
  overflow-wrap: anywhere;
}

.advisory-reason {
  color: var(--ant-color-text-secondary);
  overflow-wrap: anywhere;
  white-space: pre-wrap;
}
</style>
