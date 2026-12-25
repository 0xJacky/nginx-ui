<script setup lang="ts">
import type { TableColumnsType } from 'antdv-next'
import type { ReplaceRow } from './replaceTargets'
import type { ReplacePreview } from '@/api/cert_replace'
import { SearchOutlined } from '@antdv-next/icons'
import dayjs from 'dayjs'
import certReplace from '@/api/cert_replace'
import ConfigStatusTag from '@/components/ConfigStatusTag'
import { ConfigStatus } from '@/constants'
import { isTwoFactorCancelled, resolveErrorMessage } from '@/lib/http/error'
import {
  filterRows,
  normalizeSelection,
  replaceReasonLabel,
  selectedRows,
  toReplaceRequest,
  toReplaceRows,
  uncoveredNames,
  usedCertificateLabel,
  usedCertificates,
} from './replaceTargets'

const props = defineProps<{
  /** The certificate the sites and streams get. */
  certId?: number
}>()

const emit = defineEmits<{
  replaced: []
}>()

const open = defineModel<boolean>('open', { default: false })

const { message } = useGlobalApp()

const preview = ref<ReplacePreview>()
const loading = ref(false)
const isReviewing = ref(false)
const isApplying = ref(false)
const isUncoveredAccepted = ref(false)
const errorText = ref('')
const selectedKeys = ref<string[]>([])
const usedCertificate = ref<string>()
const keyword = ref('')

let loadSeq = 0

async function load() {
  const id = props.certId
  if (!id)
    return
  const seq = ++loadSeq
  loading.value = true
  preview.value = undefined
  selectedKeys.value = []
  isReviewing.value = false
  isUncoveredAccepted.value = false
  try {
    const r = await certReplace.preview(id)
    if (seq === loadSeq)
      preview.value = r
  }
  catch {
    // The request layer already shows the error; there is nothing to select.
    if (seq === loadSeq)
      open.value = false
  }
  finally {
    if (seq === loadSeq)
      loading.value = false
  }
}

watch(open, value => {
  if (!value) {
    loadSeq++
    return
  }
  errorText.value = ''
  usedCertificate.value = undefined
  keyword.value = ''
  void load()
}, { immediate: true })

const rows = computed(() => toReplaceRows(preview.value))
const visibleRows = computed(() => filterRows(rows.value, usedCertificate.value, keyword.value))
const chosen = computed(() => selectedRows(rows.value, selectedKeys.value))
const uncovered = computed(() => uncoveredNames(chosen.value))
const hasUntested = computed(() => chosen.value.some(row => !row.target.loaded))
const hasSyncNodes = computed(() => chosen.value.some(row => row.target.sync_nodes > 0))

const rowSelection = computed(() => ({
  selectedRowKeys: selectedKeys.value,
  preserveSelectedRowKeys: true,
  onChange: (keys: (string | number)[], _rows: ReplaceRow[], info: { type: string }) => {
    selectedKeys.value = normalizeSelection(rows.value, keys.map(String), selectedKeys.value, info.type !== 'single')
  },
  getCheckboxProps: (row: ReplaceRow) => ({ disabled: !row.selectable }),
}))

const columns = computed<TableColumnsType<ReplaceRow>>(() => [
  {
    title: $gettext('Site or stream'),
    key: 'target',
  },
  {
    title: $gettext('Certificate in use'),
    key: 'certificate',
  },
])

function review() {
  errorText.value = ''
  isUncoveredAccepted.value = false
  isReviewing.value = true
}

function back() {
  errorText.value = ''
  isReviewing.value = false
}

async function apply() {
  if (!props.certId)
    return
  isApplying.value = true
  errorText.value = ''
  try {
    const r = await certReplace.apply(props.certId, toReplaceRequest(chosen.value, isUncoveredAccepted.value))
    message.success($ngettext(
      'Certificate replaced in %{count} site or stream',
      'Certificate replaced in %{count} sites and streams',
      r.targets.length,
      {
        count: String(r.targets.length),
      },
    ))
    open.value = false
    emit('replaced')
  }
  catch (error) {
    if (isTwoFactorCancelled(error))
      return
    errorText.value = await resolveErrorMessage(error)
    // The files are not the previewed ones any more, so start over with them.
    if ((error as { response?: { status?: number } }).response?.status === 409)
      await load()
  }
  finally {
    isApplying.value = false
  }
}
</script>

<template>
  <AModal
    v-model:open="open"
    :title="$gettext('Replace on sites/streams')"
    width="960px"
    :mask-closable="false"
    :closable="!isApplying"
    :keyboard="!isApplying"
    destroy-on-hidden
  >
    <ASpin :spinning="loading">
      <div v-if="preview" class="mb-4">
        {{ $gettext('The selected sites and streams will load this certificate:') }}
        <strong class="break-anywhere">{{ preview.certificate.name }}</strong>
        <span class="replace-muted">
          · {{ preview.certificate.key_algorithm }}
          · {{ $gettext('Expiry date') }} {{ dayjs(preview.certificate.not_after).format('YYYY-MM-DD') }}
        </span>
      </div>

      <AAlert
        v-if="errorText"
        class="mb-4"
        type="error"
        show-icon
        :title="$gettext('The certificates were not replaced')"
      >
        <template #description>
          <div class="replace-error">
            {{ errorText }}
          </div>
        </template>
      </AAlert>

      <template v-if="!isReviewing">
        <AFlex wrap gap="small" class="mb-3">
          <ASelect
            v-model:value="usedCertificate"
            class="replace-filter"
            allow-clear
            :options="usedCertificates(rows)"
            :placeholder="$gettext('Certificate in use')"
          />
          <AInput
            v-model:value="keyword"
            class="replace-search"
            allow-clear
            :placeholder="$gettext('Search by name or domain')"
          >
            <template #prefix>
              <SearchOutlined class="replace-muted" />
            </template>
          </AInput>
        </AFlex>

        <ATable
          :columns="columns"
          :data-source="visibleRows"
          :row-selection="rowSelection"
          :pagination="{ size: 'small', hideOnSinglePage: true, pageSize: 10, showSizeChanger: false }"
          :locale="{ emptyText: loading ? ' ' : $gettext('No site or stream loads a certificate') }"
          row-key="key"
          size="small"
        >
          <template #bodyCell="{ column, record }">
            <div v-if="column.key === 'target'" class="break-anywhere">
              <AFlex wrap align="center" gap="small">
                <span class="font-medium">{{ (record as ReplaceRow).target.name }}</span>
                <span class="replace-muted">
                  {{ (record as ReplaceRow).target.kind === 'site' ? $gettext('Site') : $gettext('Stream') }}
                </span>
                <ConfigStatusTag
                  v-if="(record as ReplaceRow).target.status !== ConfigStatus.Enabled && (record as ReplaceRow).reason !== 'unreadable'"
                  :status="(record as ReplaceRow).target.status"
                />
              </AFlex>
              <div class="replace-muted text-xs">
                {{ (record as ReplaceRow).pair?.server_names.filter(Boolean).join(' ') }}
              </div>
            </div>
            <div v-else class="break-anywhere">
              <template v-if="(record as ReplaceRow).pair">
                <span>{{ usedCertificateLabel((record as ReplaceRow).pair!) }}</span>
                <span class="replace-muted">
                  <template v-if="(record as ReplaceRow).pair!.key_algorithm">
                    · {{ (record as ReplaceRow).pair!.key_algorithm }}
                  </template>
                  <template v-if="(record as ReplaceRow).pair!.not_after">
                    · {{ dayjs((record as ReplaceRow).pair!.not_after).format('YYYY-MM-DD') }}
                  </template>
                </span>
                <div v-if="(record as ReplaceRow).pair!.certificate_name" class="replace-muted text-xs">
                  {{ (record as ReplaceRow).pair!.certificate }}
                </div>
              </template>
              <div v-if="(record as ReplaceRow).pair?.state === 'current'" class="replace-muted text-xs">
                {{ $gettext('Already uses this certificate') }}
              </div>
              <div v-if="(record as ReplaceRow).reason" class="replace-muted text-xs">
                {{ replaceReasonLabel((record as ReplaceRow).reason!) }}
              </div>
              <div
                v-if="(record as ReplaceRow).selectable && (record as ReplaceRow).pair?.uncovered_names?.length"
                class="replace-warning text-xs"
              >
                {{ $gettext('Not valid for: %{names}', { names: (record as ReplaceRow).pair!.uncovered_names!.join(', ') }) }}
              </div>
            </div>
          </template>
        </ATable>
      </template>

      <template v-else-if="preview">
        <AAlert
          v-if="uncovered.length"
          class="mb-4"
          type="warning"
          show-icon
          :title="$gettext('The certificate is not valid for: %{names}', { names: uncovered.join(', ') })"
        >
          <template #description>
            <ACheckbox v-model:checked="isUncoveredAccepted">
              {{ $gettext('Replace anyway; browsers will show a warning for these names') }}
            </ACheckbox>
          </template>
        </AAlert>

        <p class="mt-0">
          {{ $gettext('All files are changed together. If the Nginx configuration test or the reload fails, every file gets its previous content back.') }}
        </p>
        <p v-if="hasUntested">
          {{ $gettext('Some of the files are not loaded by the Nginx of this node, so it cannot test them.') }}
        </p>
        <p v-if="hasSyncNodes">
          {{ $gettext('Files with sync nodes are sent to those nodes afterwards. Each node tests its copy itself, and a failure there does not undo the change here.') }}
        </p>

        <div class="replace-changes">
          <div v-for="row in chosen" :key="row.key" class="replace-change break-anywhere">
            <AFlex wrap align="center" gap="small">
              <span class="font-medium">{{ row.target.name }}</span>
              <span class="replace-muted text-xs">{{ row.pair.server_names.filter(Boolean).join(' ') }}</span>
            </AFlex>
            <div class="replace-diff">
              <span class="replace-removed">- ssl_certificate {{ row.pair.certificate }};</span>
              <span class="replace-removed">- ssl_certificate_key {{ row.pair.certificate_key }};</span>
              <span class="replace-added">+ ssl_certificate {{ preview.certificate.ssl_certificate }};</span>
              <span class="replace-added">+ ssl_certificate_key {{ preview.certificate.ssl_certificate_key }};</span>
            </div>
            <div v-if="row.pair.unchecked_names?.length" class="replace-muted text-xs">
              {{ $gettext('Cannot be compared with the certificate: %{names}', { names: row.pair.unchecked_names.join(', ') }) }}
            </div>
          </div>
        </div>
      </template>
    </ASpin>

    <template #footer>
      <template v-if="!isReviewing">
        <AButton @click="open = false">
          {{ $gettext('Cancel') }}
        </AButton>
        <AButton type="primary" :disabled="!chosen.length" @click="review">
          {{ $gettext('Review changes (%{count})', { count: String(chosen.length) }) }}
        </AButton>
      </template>
      <template v-else>
        <AButton :disabled="isApplying" @click="back">
          {{ $gettext('Back') }}
        </AButton>
        <AButton
          type="primary"
          :loading="isApplying"
          :disabled="uncovered.length > 0 && !isUncoveredAccepted"
          @click="apply"
        >
          {{ $gettext('Replace') }}
        </AButton>
      </template>
    </template>
  </AModal>
</template>

<style scoped lang="less">
.replace-muted {
  color: var(--ant-color-text-secondary);
}

.replace-warning {
  color: var(--ant-color-warning-text);
}

.break-anywhere {
  overflow-wrap: anywhere;
}

.replace-error {
  max-height: 240px;
  overflow: auto;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

.replace-filter,
.replace-search {
  flex: 1 1 260px;
  min-width: 0;
}

.replace-changes {
  max-height: 420px;
  overflow-y: auto;
  border-top: 1px solid var(--ant-color-split);
}

.replace-change {
  padding: 10px 0;

  & + & {
    border-top: 1px solid var(--ant-color-split);
  }
}

.replace-diff {
  margin-top: 6px;
  padding: 8px 12px;
  border-radius: 6px;
  background: var(--ant-color-fill-quaternary);
  font-family: monospace;
  font-size: 12px;

  span {
    display: block;
  }
}

.replace-removed {
  color: var(--ant-color-error-text);
}

.replace-added {
  color: var(--ant-color-success-text);
}
</style>
