import type { MarketplaceConsentDecision, MarketplaceConsentStatus } from '@/api/plugin_marketplace'
import { acknowledgeMarketplaceNotice, getMarketplaceConsent, saveMarketplaceConsent } from '@/api/plugin_marketplace'
import { useSettingsStore } from '@/pinia'

/**
 * Consent state of the marketplace disclosure, shared by the sign-in prompt,
 * the notice, the plugins page and the preferences.
 *
 * `status` belongs to the selected node, which is what the pages manage.
 * `localStatus` belongs to the node this browser signed in to, which the
 * prompt and the notice of the layout are about. Without a selected remote
 * node both are the same node.
 */
const status = shallowRef<MarketplaceConsentStatus>()
const localStatus = shallowRef<MarketplaceConsentStatus>()

interface ConsentDialog {
  open: boolean
  /** Ask the signed-in node instead of the selected one. */
  local: boolean
  /** The dialog cannot be closed without an answer. */
  required: boolean
}

const dialog = reactive<ConsentDialog>({ open: false, local: false, required: false })
const saving = ref(false)
let waiters: ((allowed: boolean) => void)[] = []

function isRemoteSelected() {
  return useSettingsStore().is_remote
}

function apply(next: MarketplaceConsentStatus, local: boolean) {
  // Without a remote node selected both states describe the same node.
  if (local || !isRemoteSelected())
    localStatus.value = next
  if (!local || !isRemoteSelected())
    status.value = next
}

async function load(local: boolean) {
  try {
    apply(await getMarketplaceConsent({ local }), local)
  }
  catch {
    // An older node has no consent endpoint. Its pages behave as before.
    if (local)
      localStatus.value = undefined
    else
      status.value = undefined
  }
}

/** Reloads the state of the selected node. */
function refresh() {
  return load(false)
}

/** Reloads the state of the node this browser signed in to. */
function refreshLocal() {
  return load(true)
}

function dialogStatus() {
  return dialog.local
    ? localStatus.value
    : status.value
}

function settle() {
  const allowed = dialogStatus()?.allowed === true
  const pending = waiters
  waiters = []
  pending.forEach(resolve => resolve(allowed))
}

/**
 * Opens the disclosure. Resolves once it closes with whether the node may
 * send marketplace requests now.
 */
function review(options: { local?: boolean, required?: boolean } = {}): Promise<boolean> {
  // A dialog that is already open keeps its node and stays required: a
  // second caller only waits for the same answer.
  if (!dialog.open) {
    dialog.local = options.local === true
    dialog.required = options.required === true
    dialog.open = true
  }
  return new Promise(resolve => {
    waiters.push(resolve)
  })
}

function close() {
  dialog.open = false
  dialog.required = false
  settle()
}

/** Records the administrator's answer for the node the dialog is about. */
async function decide(decision: MarketplaceConsentDecision) {
  saving.value = true
  try {
    apply(await saveMarketplaceConsent(decision, { local: dialog.local }), dialog.local)
    close()
  }
  finally {
    saving.value = false
  }
}

/**
 * Turns the marketplace of the selected node off from its switch in the
 * preferences. It records the same answer as "Don't allow" in the dialog.
 */
async function decline() {
  saving.value = true
  try {
    apply(await saveMarketplaceConsent('decline'), false)
  }
  finally {
    saving.value = false
  }
}

/** Dismisses the one-time notice of the signed-in node. */
async function acknowledge() {
  apply(await acknowledgeMarketplaceNotice({ local: true }), true)
}

/**
 * Makes sure the selected node may use the marketplace before a flow that
 * needs it, such as installing the DNS-01 plugin. Opens the disclosure when
 * it may not and resolves with the outcome.
 */
async function ensureAllowed(): Promise<boolean> {
  await refresh()
  if (!status.value || status.value.allowed)
    return true
  await review()
  // Read again: a dialog that was already open may have been about the
  // signed-in node instead.
  return !status.value || status.value.allowed
}

export function useMarketplaceConsent() {
  return {
    status: readonly(status),
    localStatus: readonly(localStatus),
    dialog,
    dialogStatus: computed(() => dialogStatus()),
    saving: readonly(saving),
    refresh,
    refreshLocal,
    review,
    close,
    decide,
    decline,
    acknowledge,
    ensureAllowed,
  }
}
