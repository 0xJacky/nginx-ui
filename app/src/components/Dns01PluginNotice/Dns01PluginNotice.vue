<script setup lang="ts">
import type { CatalogEntry } from '@/api/plugin_marketplace'
import type { Dns01PluginState } from '@/composables/useDns01Plugin'
import { catalogEntryName, getMarketplaceList } from '@/api/plugin_marketplace'
import { DNS01_PLUGIN_ID, useDns01Plugin } from '@/composables/useDns01Plugin'
import { useMarketplaceConsent } from '@/composables/useMarketplaceConsent'
import gettext from '@/gettext'
import { getErrorMessage } from '@/lib/http'
import InstallConfirmModal from '@/views/system/plugins/marketplace/InstallConfirmModal.vue'
import { preferredDnsPluginId } from './selection'

const props = withDefaults(defineProps<{
  /**
   * - `challenge`: the challenge method of a new certificate.
   * - `renewal`: an existing certificate that renews through DNS-01.
   * - `providers`: the provider list of a DNS credential.
   * - `https`: DNS validation in the site HTTPS card.
   */
  variant: 'challenge' | 'renewal' | 'providers' | 'https'
  /** Providers available without the plugin, for the `providers` variant. */
  providerCount?: number
}>(), {
  providerCount: 0,
})

const emit = defineEmits<{
  installed: []
}>()

const dns01 = useDns01Plugin()
const { state, enabling, installOpen, pluginId } = dns01
const consent = useMarketplaceConsent()
const { message } = useGlobalApp()
const loadingOffers = ref(false)
const selectionOpen = ref(false)
const offers = ref<CatalogEntry[]>([])
const selectedId = ref<string>()
const selectedOffer = ref<CatalogEntry>()

const visible = computed(() => state.value !== 'unknown' && state.value !== 'available')
const offerOptions = computed(() => offers.value.map(entry => ({
  label: catalogEntryName(entry, gettext.current),
  value: entry.id,
})))

async function installProviderPlugin() {
  loadingOffers.value = true
  try {
    if (!await consent.ensureAllowed())
      return

    const result = await getMarketplaceList()
    offers.value = result.plugins.filter(entry => {
      if (!entry.installable_release)
        return false
      const capabilities = entry.installable_release.manifest?.capabilities ?? entry.capabilities ?? []
      return capabilities.includes('dns01') || capabilities.includes('dns.records')
    })
    if (!offers.value.length) {
      message.warning($gettext('No compatible DNS plugins are available to install.'))
      return
    }

    selectedId.value = preferredDnsPluginId(offers.value, DNS01_PLUGIN_ID)
    if (offers.value.length === 1) {
      confirmSelection()
      return
    }
    selectionOpen.value = true
  }
  catch (error) {
    message.error(getErrorMessage(error, $gettext('Failed to load the plugin marketplace')))
  }
  finally {
    loadingOffers.value = false
  }
}

function confirmSelection() {
  const entry = offers.value.find(item => item.id === selectedId.value)
  if (!entry)
    return
  selectedOffer.value = entry
  selectionOpen.value = false
  installOpen.value = true
}

async function onInstalled() {
  await dns01.onInstalled()
  emit('installed')
}

function stateLabel(value: Dns01PluginState) {
  switch (value) {
    case 'missing':
      return $gettext('not installed')
    case 'disabled':
      return $gettext('turned off')
    default:
      return $gettext('not working right now')
  }
}

const title = computed(() => {
  const current = state.value
  switch (props.variant) {
    case 'challenge':
      if (current === 'missing')
        return $gettext('DNS-01 validation is provided by the DNS-01 plugin, which is not installed yet.')
      if (current === 'disabled')
        return $gettext('The DNS-01 plugin is installed but turned off.')
      return $gettext('The DNS-01 plugin is turned on but not working right now.')
    case 'renewal':
      return $gettext('This certificate renews through the DNS-01 plugin, which is %{state}. It cannot renew automatically until the plugin is back.', {
        state: stateLabel(current),
      })
    case 'providers':
      if (!props.providerCount) {
        return $gettext('DNS providers come with the DNS-01 plugin, which is %{state}.', {
          state: stateLabel(current),
        })
      }
      if (current === 'missing') {
        return $gettext('Only %{count} providers are available now. More providers come with the DNS-01 plugin, which is not installed.', {
          count: String(props.providerCount),
        })
      }
      if (current === 'disabled') {
        return $gettext('Only %{count} providers are available now. More providers come with the DNS-01 plugin, which is turned off.', {
          count: String(props.providerCount),
        })
      }
      return $gettext('Only %{count} providers are available now. More providers come with the DNS-01 plugin, which is not working right now.', {
        count: String(props.providerCount),
      })
    default:
      return $gettext('DNS validation needs the DNS-01 plugin, which is %{state}.', {
        state: stateLabel(current),
      })
  }
})

const installLabel = computed(() => props.variant === 'challenge'
  ? $gettext('Install DNS-01 plugin')
  : $gettext('Install plugin'))

// The challenge hint always offers the plugins page; elsewhere only when no
// button can fix it from here.
const showPluginsLink = computed(() => props.variant === 'challenge' || state.value === 'broken')
</script>

<template>
  <div v-if="visible || (variant === 'providers' && state === 'available')">
    <AAlert
      v-if="visible"
      :type="variant === 'https' ? 'info' : 'warning'"
      show-icon
      :title="title"
    >
      <template #description>
        <AFlex wrap gap="small" align="center">
          <AButton
            v-if="state === 'missing'"
            type="primary"
            size="small"
            :loading="loadingOffers"
            @click="variant === 'providers' ? installProviderPlugin() : dns01.install()"
          >
            {{ installLabel }}
          </AButton>
          <AButton
            v-else-if="state === 'disabled'"
            type="primary"
            size="small"
            :loading="enabling"
            @click="dns01.enable"
          >
            {{ $gettext('Enable plugin') }}
          </AButton>
          <AButton
            v-if="variant === 'providers' && state !== 'missing'"
            size="small"
            :loading="loadingOffers"
            @click="installProviderPlugin"
          >
            {{ installLabel }}
          </AButton>
          <AButton
            v-if="showPluginsLink"
            type="link"
            size="small"
            class="px-0"
            @click="dns01.goToPlugins"
          >
            {{ $gettext('Go to System > Plugins') }}
          </AButton>
        </AFlex>
      </template>
    </AAlert>
    <AButton
      v-else
      size="small"
      :loading="loadingOffers"
      @click="installProviderPlugin"
    >
      {{ installLabel }}
    </AButton>
    <AModal
      v-model:open="selectionOpen"
      :title="$gettext('Select plugin')"
      :ok-text="$gettext('Continue')"
      @ok="confirmSelection"
    >
      <ASelect
        v-model:value="selectedId"
        class="w-full"
        :aria-label="$gettext('Select plugin')"
        :options="offerOptions"
      />
    </AModal>
    <InstallConfirmModal
      v-model:open="installOpen"
      :entry="variant === 'providers' ? selectedOffer : undefined"
      :plugin-id="pluginId"
      @installed="onInstalled"
    />
  </div>
</template>
