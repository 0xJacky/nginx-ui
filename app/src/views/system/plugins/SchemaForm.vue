<script setup lang="ts">
import type { Rule } from 'antdv-next'
import type { SettingsField, SettingsSchema } from '@/api/plugin'
import ListFieldInput from '@/components/ListFieldInput'
import { useReadOnly } from '@/composables/useReadOnly'
import { translatePluginText as t } from '@/plugin/text'
import { changedSettingKeys } from './settingsForm'

const props = defineProps<{
  schema: SettingsSchema
  /** The stored values, what Discard goes back to. */
  saved: Record<string, unknown>
  saving?: boolean
  /** The plugin declares settings_schema.test. */
  canTest?: boolean
  testing?: boolean
  /** Messages the server tied to single settings, by key. */
  fieldErrors?: Record<string, string>
}>()

const emit = defineEmits<{
  save: []
  discard: []
  test: []
}>()

const { isReadOnly } = useReadOnly()

const values = defineModel<Record<string, unknown>>('values', {
  required: true,
})

const changedKeys = computed(() => new Set(changedSettingKeys(props.schema.settings, values.value, props.saved)))
const changedCount = computed(() => changedKeys.value.size)

function selectOptions(field: SettingsField) {
  return (field.options ?? []).map(option => ({
    value: option.value,
    label: t(option.label),
  }))
}

function listOf(key: string): string[] {
  const value = values.value[key]
  return Array.isArray(value)
    ? value as string[]
    : []
}

const rules = computed(() => {
  return props.schema.settings.reduce((acc, field) => {
    if (!field.required)
      return acc

    const message = $gettext('%{field} is required', {
      field: t(field.display_name),
    })
    acc[field.key] = field.type === 'list'
      ? [
          {
            validator: async (_rule: Rule, value: unknown) => {
              const filled = Array.isArray(value) && value.some(item => typeof item === 'string' && item.trim())
              if (!filled)
                throw new Error(message)
            },
          },
        ]
      : [
          { required: true, message },
        ]
    return acc
  }, {} as Record<string, Rule[]>)
})
</script>

<template>
  <AForm
    layout="vertical"
    :model="values"
    :rules="rules"
    @finish="emit('save')"
  >
    <AAlert
      v-if="props.schema.header"
      type="info"
      show-icon
      class="mb-4"
      :title="t(props.schema.header)"
    />

    <AFormItem
      v-for="field in props.schema.settings"
      :key="field.key"
      :name="field.key"
      :extra="t(field.help_text) || undefined"
      :required="field.required"
      :validate-status="props.fieldErrors?.[field.key] ? 'error' : undefined"
      :help="props.fieldErrors?.[field.key] || undefined"
    >
      <template #label>
        <span class="field-label">
          {{ t(field.display_name) }}
          <ATag v-if="changedKeys.has(field.key)" color="warning" class="m-0">
            {{ $gettext('Unsaved') }}
          </ATag>
        </span>
      </template>

      <ASwitch
        v-if="field.type === 'bool'"
        v-model:checked="(values[field.key] as boolean)"
      />
      <AInputNumber
        v-else-if="field.type === 'number'"
        v-model:value="(values[field.key] as number)"
        class="w-full"
      />
      <ASelect
        v-else-if="field.type === 'select'"
        v-model:value="(values[field.key] as string)"
        :options="selectOptions(field)"
        allow-clear
      />
      <AInputPassword
        v-else-if="field.type === 'secret'"
        v-model:value="(values[field.key] as string)"
        autocomplete="new-password"
      />
      <ATextarea
        v-else-if="field.type === 'textarea'"
        v-model:value="(values[field.key] as string)"
        :rows="4"
      />
      <ListFieldInput
        v-else-if="field.type === 'list'"
        :value="listOf(field.key)"
        @update:value="list => values[field.key] = list"
      />
      <AInput
        v-else
        v-model:value="(values[field.key] as string)"
      />
    </AFormItem>

    <p v-if="props.schema.footer" class="text-gray-500">
      {{ t(props.schema.footer) }}
    </p>

    <AButton
      v-if="props.canTest"
      :loading="props.testing"
      :disabled="isReadOnly || props.saving"
      class="mb-4"
      @click="emit('test')"
    >
      {{ $gettext('Test') }}
    </AButton>

    <div v-if="changedCount > 0" class="save-bar">
      <span class="save-bar-text">
        {{ $ngettext('%{count} unsaved', '%{count} unsaved', changedCount, { count: String(changedCount) }) }}
      </span>
      <div class="flex gap-2">
        <AButton :disabled="isReadOnly || props.saving" @click="emit('discard')">
          {{ $gettext('Discard') }}
        </AButton>
        <AButton type="primary" html-type="submit" :loading="props.saving">
          {{ $gettext('Save') }}
        </AButton>
      </div>
    </div>
  </AForm>
</template>

<style lang="less" scoped>
.field-label {
  display: inline-flex;
  align-items: center;
  gap: 8px;
}

// Stays in view at the bottom of the drawer while the form scrolls.
.save-bar {
  position: sticky;
  bottom: 0;
  z-index: 1;
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  justify-content: space-between;
  gap: 8px 16px;
  padding: 12px 0;
  background: var(--ant-color-bg-elevated);
  border-top: 1px solid var(--ant-color-split);
}

.save-bar-text {
  color: var(--ant-color-text-secondary);
}
</style>
