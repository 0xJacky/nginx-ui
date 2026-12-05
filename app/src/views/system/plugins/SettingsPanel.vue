<script setup lang="ts">
import type { PluginInfo, PluginSettingsTestResult, SettingsSchema } from '@/api/plugin'
import pluginApi from '@/api/plugin'
import PluginSlot from '@/components/PluginSlot'
import { getErrorMessage } from '@/lib/http'
import { usePluginStore } from '@/plugin'
import SchemaForm from './SchemaForm.vue'
import { cloneSettings, translatePluginText } from './settingsForm'

const props = defineProps<{
  plugin?: PluginInfo
  /** The values are fetched when the panel becomes visible. */
  active: boolean
}>()

const { message } = useGlobalApp()
const pluginStore = usePluginStore()

const loading = ref(false)
const saving = ref(false)
const testing = ref(false)
const testResult = ref<PluginSettingsTestResult | null>(null)
const error = ref('')
const schema = ref<SettingsSchema | null>(null)
const values = ref<Record<string, unknown>>({})
/** What the server stores, the form compares against it. */
const savedValues = ref<Record<string, unknown>>({})

function applyValues(next: Record<string, unknown> | undefined) {
  testResult.value = null
  savedValues.value = cloneSettings(next ?? {})
  values.value = cloneSettings(next ?? {})
}

function discard() {
  values.value = cloneSettings(savedValues.value)
}

/** A plugin may replace the generated form with its own component. */
const customPanel = computed(() => {
  const id = props.plugin?.id
  return id ? pluginStore.settingsPanels[id] : undefined
})

async function load() {
  const id = props.plugin?.id
  if (!id)
    return

  loading.value = true
  error.value = ''
  try {
    const data = await pluginApi.getSettings(id)
    schema.value = data.schema ?? props.plugin?.settings_schema ?? null
    applyValues(data.values)
  }
  catch (e) {
    error.value = getErrorMessage(e, $gettext('Failed to load the plugin settings'))
  }
  finally {
    loading.value = false
  }
}

/**
 * Secret fields come back as a placeholder. Sending it back unchanged is what
 * tells the backend to keep the value it already stores.
 */
async function save(next?: Record<string, unknown>) {
  const id = props.plugin?.id
  if (!id)
    return

  saving.value = true
  error.value = ''
  try {
    const data = await pluginApi.saveSettings(id, next ?? values.value)
    schema.value = data.schema ?? schema.value
    applyValues(data.values)
    message.success($gettext('Plugin settings saved'))
  }
  catch (e) {
    error.value = getErrorMessage(e, $gettext('Failed to save the plugin settings'))
  }
  finally {
    saving.value = false
  }
}

/** Only a plugin that declares settings_schema.test can be asked. */
const canTest = computed(() => !!schema.value?.test)

/**
 * Asks the plugin to test settings without storing them. It never rejects, so
 * a failing plugin cannot break the panel: every failure is a result with
 * `ok: false`. The answer holds a short message only, never the settings.
 */
async function test(next?: Record<string, unknown>): Promise<PluginSettingsTestResult> {
  const id = props.plugin?.id
  if (!id || !canTest.value) {
    return {
      ok: false,
      message: $gettext('This plugin cannot test its settings'),
    }
  }

  testing.value = true
  let outcome: PluginSettingsTestResult
  try {
    const result = await pluginApi.testSettings(id, next ?? values.value)
    outcome = {
      ok: !!result?.ok,
      message: typeof result?.message === 'string'
        ? result.message
        : '',
      field: typeof result?.field === 'string'
        ? result.field
        : undefined,
    }
  }
  catch (e) {
    outcome = {
      ok: false,
      message: getErrorMessage(e, $gettext('Failed to test the plugin settings')),
    }
  }
  finally {
    testing.value = false
  }
  testResult.value = outcome
  return outcome
}

const testFieldLabel = computed(() => {
  const key = testResult.value?.field
  if (!key)
    return ''
  const field = schema.value?.settings?.find(item => item.key === key)
  return field
    ? translatePluginText(field.display_name)
    : key
})

watch(() => [props.active, props.plugin?.id] as const, ([active, id]) => {
  if (active && id)
    void load()
}, { immediate: true })
</script>

<template>
  <ASpin :spinning="loading">
    <AAlert
      v-if="error"
      type="error"
      show-icon
      class="mb-4"
      :title="error"
    />

    <component
      :is="customPanel"
      v-if="customPanel"
      :settings="values"
      :save="save"
      :test="canTest ? test : undefined"
    />
    <SchemaForm
      v-else-if="schema?.settings?.length"
      v-model:values="values"
      :schema="schema"
      :saved="savedValues"
      :saving="saving"
      :testing="testing"
      :can-test="canTest"
      @save="save()"
      @discard="discard"
      @test="test()"
    />
    <AEmpty v-else-if="!loading" :description="$gettext('This plugin has no settings.')" />
    <AAlert
      v-if="testResult && !customPanel"
      :type="testResult.ok ? 'success' : 'error'"
      show-icon
      class="mt-4"
      :title="testResult.ok ? $gettext('Settings test passed') : $gettext('Settings test failed')"
      :description="[testFieldLabel, testResult.message].filter(Boolean).join(': ') || undefined"
    />

    <PluginSlot
      v-if="props.plugin"
      :name="`plugin.settings:${props.plugin.id}`"
      :context="{ settings: values }"
    />
  </ASpin>
</template>
