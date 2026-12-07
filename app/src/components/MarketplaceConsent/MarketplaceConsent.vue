<script setup lang="ts">
import type { MarketplaceConsentDecision } from '@/api/plugin_marketplace'
import { useGlobalApp } from '@/composables/useGlobalApp'
import { useMarketplaceConsent } from '@/composables/useMarketplaceConsent'
import { getErrorMessage } from '@/lib/http'
import { isTwoFactorCancelled } from '@/lib/http/error'
import { marketplaceConsentView } from '@/lib/plugin/marketplaceConsent'
import { useSettingsStore } from '@/pinia'
import MarketplaceDisclosure from './MarketplaceDisclosure.vue'

const router = useRouter()
const { message } = useGlobalApp()
const consent = useMarketplaceConsent()
const { localStatus, dialog, dialogStatus, saving } = consent
const settingsStore = useSettingsStore()

// A new installation asks the first administrator who signs in, before any
// marketplace request is sent. The answer is stored on the node, so the
// prompt appears once. It is about the node this browser signed in to; a
// selected remote node is asked on its own plugins page.
onMounted(async () => {
  await consent.refreshLocal()
  if (localStatus.value?.prompt && !dialog.open)
    void consent.review({ local: true, required: true })
})

const view = computed(() => marketplaceConsentView(dialogStatus.value))
const isAllowed = computed(() => view.value === 'allowed')

const title = computed(() => isAllowed.value
  ? $gettext('Plugin marketplace requests')
  : $gettext('Allow plugin marketplace requests?'))

// The dialog names the node when it is not the one the browser signed in to.
const remoteNodeName = computed(() => !dialog.local && settingsStore.is_remote
  ? settingsStore.node.name
  : '')

async function decide(decision: MarketplaceConsentDecision) {
  try {
    await consent.decide(decision)
    message.success(decision === 'accept'
      ? $gettext('Marketplace requests are allowed')
      : $gettext('Marketplace requests are turned off'))
  }
  catch (e) {
    if (!isTwoFactorCancelled(e))
      message.error(getErrorMessage(e, $gettext('Failed to save your choice')))
  }
}

function onCancel() {
  if (!dialog.required)
    consent.close()
}

// The one-time notice of an installation that ran before the disclosure.
const dismissing = ref(false)

async function dismissNotice() {
  if (dismissing.value)
    return
  dismissing.value = true
  try {
    await consent.acknowledge()
  }
  catch (e) {
    message.error(getErrorMessage(e, $gettext('Failed to dismiss the notice')))
  }
  finally {
    dismissing.value = false
  }
}

function openDetails() {
  void consent.review({ local: true })
}

function openSettings() {
  router.push({
    path: '/preference',
    query: { tab: 'plugin' },
  })
}
</script>

<template>
  <AAlert
    v-if="localStatus?.notice"
    class="marketplace-notice"
    type="info"
    show-icon
    closable
    data-testid="marketplace-notice"
    :title="$gettext('Nginx UI contacts the plugin marketplace')"
    @close="dismissNotice"
  >
    <template #description>
      <div>
        {{ $gettext('This installation contacts the plugin marketplace at plugins.nginxui.com once a day and when you open the Plugins page, and downloads the DNS-01 plugin when a certificate needs it and it is missing. Installations that existed before this notice was added keep doing so unless you turn it off. The requests carry no instance ID or account, but the servers see your public IP address.') }}
      </div>
      <AFlex class="mt-2" wrap="wrap" gap="small">
        <AButton size="small" type="primary" :loading="dismissing" @click="dismissNotice">
          {{ $gettext('Got it') }}
        </AButton>
        <AButton size="small" @click="openDetails">
          {{ $gettext('Details') }}
        </AButton>
        <AButton size="small" @click="openSettings">
          {{ $gettext('Plugin settings') }}
        </AButton>
      </AFlex>
    </template>
  </AAlert>

  <AModal
    :open="dialog.open"
    :title="title"
    :width="640"
    :closable="!dialog.required"
    :mask-closable="false"
    :keyboard="!dialog.required"
    :styles="{ body: { maxHeight: '60vh', overflowY: 'auto' } }"
    centered
    @cancel="onCancel"
  >
    <AAlert
      v-if="remoteNodeName"
      class="mb-3"
      type="info"
      show-icon
      :title="$gettext('This choice is for the node %{name}.', { name: remoteNodeName })"
    />
    <AAlert
      v-else-if="dialog.required"
      class="mb-3"
      type="info"
      show-icon
      :title="$gettext('Nothing is sent to the marketplace until you choose.')"
    />
    <MarketplaceDisclosure :sources="dialogStatus?.sources" data-testid="marketplace-consent" />

    <template #footer>
      <template v-if="isAllowed">
        <AButton danger :loading="saving" data-testid="marketplace-consent-decline" @click="decide('decline')">
          {{ $gettext('Turn off marketplace requests') }}
        </AButton>
        <AButton type="primary" @click="consent.close()">
          {{ $gettext('Close') }}
        </AButton>
      </template>
      <template v-else>
        <AButton :loading="saving" data-testid="marketplace-consent-decline" @click="decide('decline')">
          {{ $gettext('Don\'t allow') }}
        </AButton>
        <AButton type="primary" :loading="saving" data-testid="marketplace-consent-accept" @click="decide('accept')">
          {{ $gettext('Allow') }}
        </AButton>
      </template>
    </template>
  </AModal>
</template>

<style lang="less" scoped>
// Lines up with the page content below, which the layout pads by 20px.
.marketplace-notice {
  margin: 20px 20px 0;

  // The page content has no side padding on phones either.
  @media (max-width: 512px) {
    margin: 12px 0 0;
  }
}
</style>
