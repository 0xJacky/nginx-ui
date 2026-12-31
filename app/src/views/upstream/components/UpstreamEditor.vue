<script setup lang="ts">
import type { SelectProps } from 'antdv-next'
import type { ServerState } from '../sticky'
import type { ManagedUpstream, ManagedUpstreamServer, UpstreamMethod, UpstreamReference, UpstreamSticky } from '@/api/upstream'
import { DeleteOutlined, PlusOutlined } from '@antdv-next/icons'
import { watchDebounced } from '@vueuse/core'
import { message } from 'antdv-next'
import upstream from '@/api/upstream'
import CodeEditor from '@/components/CodeEditor'
import NodeSelector from '@/components/NodeSelector'
import { useReadOnly } from '@/composables/useReadOnly'
import { translateError } from '@/lib/http/error'
import { normalizeHttpError } from '@/lib/http/normalizeError'
import { useNodeAvailabilityStore } from '@/pinia/moudule/nodeAvailability'
import ManagedSiteAlert from '@/views/site/components/ManagedSiteAlert.vue'
import { refusingIngress } from '../ingressOwner'
import { hasResolverAddress } from '../resolver'
import { defaultSticky, serverState, setServerState, stickyCookieName, withSameSite } from '../sticky'
import { initialSyncTargets, syncTargetsPayload } from '../syncTargets'
import { DEFAULT_ZONE_SIZE_KB, kbToZoneSize, MIN_ZONE_SIZE_KB, zoneSizeToKb } from '../zoneSize'

const props = defineProps<{
  // Name of the upstream to edit; empty to create a new one.
  name?: string
  // Nodes a new group reaches through a directory deploy.
  inheritedSyncNodeIds?: number[]
  // Whether nginx has session persistence and drain mode.
  isStickySupported?: boolean
  // Whether nginx can look up servers while it runs.
  isResolveSupported?: boolean
  // DNS servers of the machine nginx runs on, offered as the default.
  systemResolver?: string
}>()

const emit = defineEmits<{
  saved: [name: string]
}>()

const { isReadOnly } = useReadOnly()

const open = defineModel<boolean>('open', { default: false })

// The select needs a non-empty value for the default method.
type FormMethod = Exclude<UpstreamMethod, ''> | 'round_robin'

interface FormState extends Omit<ManagedUpstream, 'method' | 'zone_size' | 'sticky'> {
  method: FormMethod
  isSticky: boolean
  // Kept while the switch is off, so turning it back on restores the values.
  sticky: UpstreamSticky
  zoneSizeKb: number | null
}

function createServer(): ManagedUpstreamServer {
  return {
    address: '',
    weight: null,
    max_fails: null,
    fail_timeout: '',
    backup: false,
    down: false,
    drain: false,
  }
}

function createForm(): FormState {
  return {
    name: '',
    method: 'round_robin',
    hash_key: '',
    consistent: false,
    keepalive: 0,
    // New groups share their balancing state across worker processes.
    zone: true,
    zoneSizeKb: DEFAULT_ZONE_SIZE_KB,
    resolve: false,
    resolver: props.systemResolver ?? '',
    isSticky: false,
    sticky: defaultSticky(),
    servers: [
      createServer(),
    ],
    extra_directives: '',
  }
}

const form = reactive<FormState>(createForm())
const references = ref<UpstreamReference[]>([])
const filePath = ref('')
const isLoading = ref(false)
const isSaving = ref(false)
const previewContent = ref('')
const previewError = ref('')

const isEditing = computed(() => !!props.name)

// Kept out of the form: the targets are not part of the previewed file.
const loadedSync = ref(initialSyncTargets())
const sync = ref(initialSyncTargets())
const inheritedNodeIds = ref<number[]>([])

const nodeStore = useNodeAvailabilityStore()
// A stored target counts too: it may be disabled, and stays removable.
const hasNodes = computed(() => nodeStore.getAllNodes().length > 0 || loadedSync.value.nodeIds.length > 0)

function nodeName(id: number) {
  return nodeStore.getNodeStatus(id)?.name ?? `#${id}`
}

// A group an ingress generates is overwritten by the ingress's next apply, so
// the form stays locked until the operator chooses to edit it anyway; the save
// then carries the force flag.
const managedBy = ref('')
const forceManaged = ref(false)
const isManagedLocked = computed(() => !!managedBy.value && !forceManaged.value)

// The list labels a locked group's action "View", so its drawer says so too.
const drawerTitle = computed(() => {
  if (!isEditing.value)
    return $gettext('Create Upstream')
  const name = props.name ?? ''
  return isManagedLocked.value
    ? $gettext('View Upstream %{name}', { name })
    : $gettext('Edit Upstream %{name}', { name })
})

const extraDirectivesPlaceholder = 'keepalive_timeout 60s;\nkeepalive_requests 1000;'

const methodOptions = computed<SelectProps['options']>(() => [
  {
    label: $gettext('Round Robin (default)'),
    value: 'round_robin',
  },
  {
    label: $gettext('Least Connections (least_conn)'),
    value: 'least_conn',
  },
  {
    label: $gettext('IP Hash (ip_hash)'),
    value: 'ip_hash',
  },
  {
    label: $gettext('Hash (hash)'),
    value: 'hash',
  },
  {
    label: $gettext('Random (random)'),
    value: 'random',
  },
])

const cookiePlaceholder = computed(() => stickyCookieName(props.name || form.name))

const stickyRequirement = computed(() => $gettext('Needs nginx 1.29.6 or later'))

const isResolverMissing = computed(() => !!form.resolve && !hasResolverAddress(form.resolver))
const isResolveLocked = computed(() => !props.isResolveSupported && !form.resolve)
// The addresses that were found are kept in the zone.
const isZoneRequired = computed(() => !!form.resolve && !/^\s*zone\s/m.test(form.extra_directives ?? ''))
watch(isZoneRequired, isRequired => {
  if (isRequired)
    form.zone = true
})

// What a group already uses stays editable, so it can be turned off again.
const isStickyLocked = computed(() => !props.isStickySupported && !form.isSticky)
const isDrainOffered = computed(() => props.isStickySupported || form.servers.some(server => server.drain))

const serverStateOptions = computed<SelectProps['options']>(() => [
  {
    label: $gettext('On'),
    value: 'on',
  },
  {
    label: $gettext('Drain'),
    value: 'drain',
    disabled: !isDrainOffered.value,
    title: isDrainOffered.value
      ? undefined
      : stickyRequirement.value,
  },
  {
    label: $gettext('Off'),
    value: 'down',
  },
])

// Without session persistence no client is bound to a server, so a draining
// server gets no requests at all.
const isDrainPointless = computed(() => form.servers.some(server => server.drain)
  && !form.isSticky && !/^\s*sticky\s/m.test(form.extra_directives ?? ''))

const sameSiteOptions: SelectProps['options'] = [
  {
    label: 'Lax',
    value: 'lax',
  },
  {
    label: 'Strict',
    value: 'strict',
  },
  {
    label: 'None',
    value: 'none',
  },
  {
    label: '-',
    value: '',
  },
]

// nginx rejects `backup` together with these methods.
const isBackupSupported = computed(() => !['hash', 'ip_hash', 'random'].includes(form.method))

function toPayload(): ManagedUpstream {
  const { zoneSizeKb, isSticky, sticky, ...rest } = form
  return {
    ...rest,
    name: props.name || form.name.trim(),
    method: form.method === 'round_robin'
      ? ''
      : form.method,
    zone_size: form.zone
      ? kbToZoneSize(zoneSizeKb)
      : undefined,
    sticky: isSticky
      ? {
          ...sticky,
          cookie: sticky.cookie.trim() || cookiePlaceholder.value,
        }
      : undefined,
    servers: form.servers.map(server => ({
      ...server,
      backup: isBackupSupported.value && server.backup,
      weight: server.weight ?? undefined,
      max_fails: server.max_fails ?? undefined,
    })),
  }
}

async function load() {
  Object.assign(form, createForm())
  references.value = []
  filePath.value = ''
  previewContent.value = ''
  previewError.value = ''
  managedBy.value = ''
  forceManaged.value = false
  loadedSync.value = initialSyncTargets()
  sync.value = initialSyncTargets()
  inheritedNodeIds.value = props.inheritedSyncNodeIds ?? []

  if (!props.name)
    return

  isLoading.value = true
  try {
    const detail = await upstream.getManaged(props.name)
    Object.assign(form, {
      name: detail.name,
      method: detail.method || 'round_robin',
      hash_key: detail.hash_key ?? '',
      consistent: detail.consistent,
      keepalive: detail.keepalive,
      // Groups saved without a zone keep it off until the operator opts in.
      zone: detail.zone,
      zoneSizeKb: zoneSizeToKb(detail.zone_size) ?? DEFAULT_ZONE_SIZE_KB,
      resolve: detail.resolve ?? false,
      resolver: detail.resolver || (props.systemResolver ?? ''),
      isSticky: !!detail.sticky,
      sticky: detail.sticky
        ? {
            // Attributes the cookie does not set stay unset.
            expires: '',
            domain: '',
            path: '',
            samesite: '',
            ...detail.sticky,
          }
        : defaultSticky(),
      servers: detail.servers.length > 0
        ? detail.servers.map(server => ({
            ...createServer(),
            ...server,
          }))
        : [
            createServer(),
          ],
      extra_directives: detail.extra_directives ?? '',
    })
    references.value = detail.references
    loadedSync.value = initialSyncTargets(detail)
    sync.value = initialSyncTargets(detail)
    inheritedNodeIds.value = detail.inherited_sync_node_ids ?? []
    managedBy.value = detail.managed_by ?? ''
    filePath.value = detail.path
    previewContent.value = detail.content
  }
  catch {
    open.value = false
  }
  finally {
    isLoading.value = false
  }
}

watch(open, value => {
  if (value)
    load()
}, { immediate: true })

async function refreshPreview() {
  // The server refuses a read-only user the preview; load() shows the file.
  if (!open.value || isLoading.value || isReadOnly.value)
    return
  const payload = toPayload()
  // Nothing useful to validate until the new upstream has a name.
  if (!payload.name) {
    previewContent.value = ''
    previewError.value = ''
    return
  }
  try {
    const res = await upstream.previewManaged(payload)
    previewContent.value = res.content
    previewError.value = ''
  }
  catch (error) {
    previewError.value = await translateError(normalizeHttpError(error))
  }
}

watchDebounced(form, refreshPreview, { debounce: 300, deep: true })

function addServer() {
  form.servers.push(createServer())
}

function removeServer(index: number) {
  form.servers.splice(index, 1)
}

async function save() {
  isSaving.value = true
  try {
    const payload = {
      ...toPayload(),
      ...syncTargetsPayload(loadedSync.value, sync.value),
    }
    const detail = isEditing.value
      ? await upstream.updateManaged(payload.name, payload, forceManaged.value)
      : await upstream.createManaged(payload)
    message.success($gettext('Upstream %{name} saved and Nginx reloaded', { name: detail.name }))
    emit('saved', detail.name)
    open.value = false
  }
  catch (error) {
    // The request layer already shows the error, including nginx -t output.
    // An ingress that claimed the group after it was opened locks the form.
    const ingress = refusingIngress(error)
    if (ingress) {
      managedBy.value = `ingress:${ingress}`
      forceManaged.value = false
    }
  }
  finally {
    isSaving.value = false
  }
}
</script>

<template>
  <ADrawer
    v-model:open="open"
    :title="drawerTitle"
    :size="760"
    destroy-on-hidden
    data-testid="upstream-editor"
  >
    <ASpin :spinning="isLoading">
      <ManagedSiteAlert
        v-model:force="forceManaged"
        :managed-by="managedBy"
        class="mb-4"
      />
      <AForm
        layout="vertical"
        :disabled="isManagedLocked || isReadOnly"
      >
        <AFormItem
          :label="$gettext('Name')"
          required
          :extra="$gettext('Sites use it as proxy_pass http://%{name};', { name: form.name || 'name' })"
        >
          <AInput
            v-model:value="form.name"
            class="max-w-100"
            :disabled="isEditing"
            placeholder="backend_pool"
            data-testid="upstream-name"
          />
        </AFormItem>

        <AFormItem :label="$gettext('Load Balancing Method')">
          <ASelect
            v-model:value="form.method"
            class="w-full max-w-100"
            :options="methodOptions"
            data-testid="upstream-method"
          />
        </AFormItem>

        <AFlex
          v-if="form.method === 'hash'"
          gap="middle"
          wrap
          align="end"
        >
          <AFormItem
            :label="$gettext('Hash Key')"
            required
            class="min-w-60 flex-1"
          >
            <AInput
              v-model:value="form.hash_key"
              placeholder="$request_uri"
            />
          </AFormItem>
          <AFormItem :label="$gettext('Consistent Hashing')">
            <ASwitch v-model:checked="form.consistent" />
          </AFormItem>
        </AFlex>

        <AFormItem
          :label="$gettext('Servers')"
          required
        >
          <div class="flex flex-col gap-3">
            <div class="hidden md:grid server-grid gap-2 text-xs text-gray-500 dark:text-gray-400">
              <span>{{ $gettext('Address') }}</span>
              <span>{{ $gettext('Weight') }}</span>
              <span>{{ $gettext('Max Fails') }}</span>
              <span>{{ $gettext('Fail Timeout') }}</span>
              <span>{{ $gettext('Backup') }}</span>
              <span>{{ $gettext('State') }}</span>
              <span />
            </div>
            <div
              v-for="(server, index) in form.servers"
              :key="index"
              class="grid server-grid gap-2 items-center"
              data-testid="upstream-server-row"
            >
              <AInput
                v-model:value="server.address"
                placeholder="127.0.0.1:8080"
                :aria-label="$gettext('Address')"
                data-testid="upstream-server-address"
              />
              <AInputNumber
                v-model:value="server.weight"
                class="w-full"
                :min="1"
                placeholder="1"
                :aria-label="$gettext('Weight')"
              />
              <AInputNumber
                v-model:value="server.max_fails"
                class="w-full"
                :min="0"
                placeholder="1"
                :aria-label="$gettext('Max Fails')"
              />
              <AInput
                v-model:value="server.fail_timeout"
                placeholder="10s"
                :aria-label="$gettext('Fail Timeout')"
              />
              <!-- A control's own disabled overrides the form's, even when it
                   is false, so the ones that set it repeat the managed lock. -->
              <ATooltip :title="isBackupSupported ? '' : $gettext('Not available with this load balancing method')">
                <ACheckbox
                  v-model:checked="server.backup"
                  :disabled="isManagedLocked || isReadOnly || !isBackupSupported"
                  :aria-label="$gettext('Backup')"
                >
                  <span class="md:hidden">{{ $gettext('Backup') }}</span>
                </ACheckbox>
              </ATooltip>
              <ASelect
                class="w-full"
                :value="serverState(server)"
                :options="serverStateOptions"
                :aria-label="$gettext('State')"
                data-testid="upstream-server-state"
                @change="value => setServerState(server, value as ServerState)"
              />
              <AButton
                type="text"
                danger
                :disabled="isManagedLocked || isReadOnly || form.servers.length <= 1"
                :aria-label="$gettext('Remove')"
                @click="removeServer(index)"
              >
                <template #icon>
                  <DeleteOutlined />
                </template>
              </AButton>
            </div>
            <AButton
              block
              type="dashed"
              data-testid="upstream-add-server"
              @click="addServer"
            >
              <template #icon>
                <PlusOutlined />
              </template>
              {{ $gettext('Add Server') }}
            </AButton>
            <span class="text-xs text-gray-500 dark:text-gray-400">
              {{ $gettext('Drain keeps the clients already bound to the server and sends it no new ones. Off moves everyone to another server at once.') }}
            </span>
            <AAlert
              v-if="isDrainPointless"
              type="info"
              show-icon
              :title="$gettext('Session persistence is off, so a draining server gets no requests, the same as Off.')"
              data-testid="upstream-drain-hint"
            />
          </div>
        </AFormItem>

        <AFormItem
          :label="$gettext('Look Up Domains While Running')"
          :validate-status="isResolverMissing ? 'error' : undefined"
          :extra="$gettext('Nginx follows address changes of the servers, and still starts when a domain cannot be resolved. Without it, one unknown domain keeps Nginx and all its sites from starting.')"
        >
          <AFlex
            gap="middle"
            align="center"
            wrap
          >
            <ATooltip :title="isResolveLocked ? $gettext('Needs nginx 1.27.3 or later') : ''">
              <ASwitch
                v-model:checked="form.resolve"
                :disabled="isManagedLocked || isReadOnly || isResolveLocked"
                :aria-label="$gettext('Look Up Domains While Running')"
                data-testid="upstream-resolve-enabled"
              />
            </ATooltip>
            <ASpaceCompact
              v-if="form.resolve"
              class="w-full max-w-100"
            >
              <ASpaceAddon>{{ $gettext('DNS Servers') }}</ASpaceAddon>
              <AInput
                v-model:value="form.resolver"
                class="min-w-0"
                placeholder="127.0.0.11 valid=10s"
                :aria-label="$gettext('DNS Servers')"
                data-testid="upstream-resolver"
              />
            </ASpaceCompact>
          </AFlex>
          <ATypographyText
            v-if="isResolverMissing"
            type="danger"
            role="alert"
            data-testid="upstream-resolver-missing"
          >
            {{ $gettext('DNS servers are missing; enter those of the machine or container nginx runs on, such as 127.0.0.11 in a Docker network') }}
          </ATypographyText>
        </AFormItem>

        <AFormItem
          :label="$gettext('Session Persistence')"
        >
          <ATooltip :title="isStickyLocked ? stickyRequirement : ''">
            <ASwitch
              v-model:checked="form.isSticky"
              :disabled="isManagedLocked || isReadOnly || isStickyLocked"
              :aria-label="$gettext('Session Persistence')"
              data-testid="upstream-sticky-enabled"
            />
          </ATooltip>
          <div class="mt-2 text-gray-500 dark:text-gray-400">
            {{ $gettext('Keeps a client on the same server with a cookie. Turn it on only for applications that store sessions on the server itself: it makes the load less even.') }}
          </div>
          <div
            v-if="form.isSticky"
            class="mt-3 grid grid-cols-1 gap-x-4 md:grid-cols-2"
          >
            <AFormItem
              :label="$gettext('Cookie Name')"
              :extra="$gettext('Groups used by the same site need different names.')"
            >
              <AInput
                v-model:value="form.sticky.cookie"
                :placeholder="cookiePlaceholder"
                data-testid="upstream-sticky-cookie"
              />
            </AFormItem>
            <AFormItem
              :label="$gettext('Cookie Lifetime')"
              :extra="$gettext('For example 1h; empty lasts until the browser is closed.')"
            >
              <AInput
                v-model:value="form.sticky.expires"
                placeholder="1h"
              />
            </AFormItem>
            <AFormItem :label="$gettext('Cookie Path')">
              <AInput
                v-model:value="form.sticky.path"
                placeholder="/"
              />
            </AFormItem>
            <AFormItem
              :label="$gettext('Cookie Domain')"
              :extra="$gettext('Empty limits the cookie to the host of the request.')"
            >
              <AInput
                v-model:value="form.sticky.domain"
                placeholder=".example.com"
              />
            </AFormItem>
            <AFormItem label="SameSite">
              <ASelect
                :value="form.sticky.samesite"
                :options="sameSiteOptions"
                aria-label="SameSite"
                data-testid="upstream-sticky-samesite"
                @change="value => form.sticky = withSameSite(form.sticky, value as UpstreamSticky['samesite'])"
              />
            </AFormItem>
            <AFormItem :label="$gettext('Cookie Attributes')">
              <AFlex
                gap="middle"
                wrap
              >
                <ACheckbox v-model:checked="form.sticky.httponly">
                  HttpOnly
                </ACheckbox>
                <ATooltip :title="$gettext('Only when every site using this group is served over HTTPS')">
                  <ACheckbox
                    v-model:checked="form.sticky.secure"
                    :disabled="isManagedLocked || isReadOnly || (form.sticky.samesite === 'none' && form.sticky.secure)"
                  >
                    Secure
                  </ACheckbox>
                </ATooltip>
              </AFlex>
            </AFormItem>
          </div>
        </AFormItem>

        <AFormItem
          :label="$gettext('Shared Memory Zone')"
          :extra="$gettext('Keeps the group\'s state in shared memory as zone %{name}, so every worker process balances across the same servers and shares their failure counts. Without it each worker balances on its own.', { name: form.name || 'name' })"
        >
          <AFlex
            gap="middle"
            align="center"
            wrap
          >
            <ASwitch
              v-model:checked="form.zone"
              :disabled="isManagedLocked || isReadOnly || isZoneRequired"
              :aria-label="$gettext('Shared Memory Zone')"
              data-testid="upstream-zone-enabled"
            />
            <ASpaceCompact v-if="form.zone">
              <AInputNumber
                v-model:value="form.zoneSizeKb"
                class="w-30"
                :min="MIN_ZONE_SIZE_KB"
                :precision="0"
                :aria-label="$gettext('Zone Size')"
                data-testid="upstream-zone-size"
              />
              <ASpaceAddon>KB</ASpaceAddon>
            </ASpaceCompact>
          </AFlex>
        </AFormItem>

        <AFormItem
          :label="$gettext('Keepalive')"
          :extra="$gettext('Idle connections to keep open per worker; 0 disables it. Proxied sites also need proxy_http_version 1.1 and an empty Connection header.')"
        >
          <ASpaceCompact>
            <AInputNumber
              v-model:value="form.keepalive"
              class="w-30"
              :min="0"
            />
            <ASpaceAddon>{{ $gettext('Connections') }}</ASpaceAddon>
          </ASpaceCompact>
        </AFormItem>

        <AFormItem
          :label="$gettext('Additional Directives')"
          :extra="$gettext('One directive per line, for example keepalive_timeout or keepalive_requests.')"
        >
          <ATextarea
            v-model:value="form.extra_directives"
            class="font-mono"
            :auto-size="{ minRows: 2, maxRows: 6 }"
            :placeholder="extraDirectivesPlaceholder"
          />
        </AFormItem>

        <AFormItem
          v-if="hasNodes || inheritedNodeIds.length > 0"
          :label="$gettext('Sync to other nodes')"
          :extra="$gettext('Later changes to this group, including switching a server off, follow to these nodes. Removing a node here leaves the file on it.')"
        >
          <NodeSelector
            v-if="hasNodes"
            v-model:target="sync.nodeIds"
            hidden-local
            data-testid="upstream-sync-nodes"
          />
          <ACheckbox
            v-if="sync.nodeIds.length > 0"
            v-model:checked="sync.overwrite"
            class="mt-2"
            data-testid="upstream-sync-overwrite"
          >
            {{ $gettext('Overwrite the file if it already exists on the node') }}
          </ACheckbox>
          <div
            v-if="inheritedNodeIds.length > 0"
            class="mt-2 flex flex-wrap items-center gap-2 text-gray-500 dark:text-gray-400"
            data-testid="upstream-sync-inherited"
          >
            <span>{{ $gettext('Inherited from a directory deploy:') }}</span>
            <ATag
              v-for="id in inheritedNodeIds"
              :key="id"
              class="me-0"
            >
              {{ nodeName(id) }}
            </ATag>
          </div>
        </AFormItem>

        <AFormItem
          v-if="isEditing"
          :label="$gettext('Referenced By')"
        >
          <div
            v-if="references.length > 0"
            class="flex flex-wrap gap-2"
          >
            <ATag
              v-for="reference in references"
              :key="reference.path"
              color="blue"
            >
              {{ reference.name }}
            </ATag>
          </div>
          <span
            v-else
            class="text-gray-500 dark:text-gray-400"
          >
            {{ $gettext('No site uses this upstream yet.') }}
          </span>
        </AFormItem>

        <AFormItem
          :label="$gettext('Configuration Preview')"
          :extra="filePath"
        >
          <AAlert
            v-if="previewError"
            type="warning"
            show-icon
            class="mb-2"
            :title="previewError"
            data-testid="upstream-preview-error"
          />
          <CodeEditor
            :content="previewContent"
            readonly
            default-height="180px"
          />
        </AFormItem>
      </AForm>
    </ASpin>

    <template #footer>
      <AFlex justify="end" gap="small">
        <AButton @click="open = false">
          {{ $gettext('Cancel') }}
        </AButton>
        <AButton
          type="primary"
          :loading="isSaving"
          :disabled="isManagedLocked || isReadOnly"
          data-testid="upstream-save"
          @click="save"
        >
          {{ $gettext('Save') }}
        </AButton>
      </AFlex>
    </template>
  </ADrawer>
</template>

<style scoped>
.server-grid {
  grid-template-columns: 1fr;
}

@media (min-width: 768px) {
  .server-grid {
    grid-template-columns: minmax(0, 1fr) 70px 70px 70px 56px 92px 32px;
  }
}
</style>
