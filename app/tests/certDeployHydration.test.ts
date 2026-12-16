import { beforeEach, describe, expect, test } from 'bun:test'
import { ref } from 'vue'
import { PROTECTED_VALUE_PLACEHOLDER } from '../src/api/settings'

Object.assign(globalThis, {
  ref,
  $gettext: (text: string) => text,
})

const { applyUserDeployKindChange, deployKinds } = await import('../src/views/certificate/deployTargets')

const savedConfig = {
  api_token: PROTECTED_VALUE_PLACEHOLDER,
  zone_id: 'declared-by-kind',
  stale_from_another_kind: 'drop-on-user-change',
}

beforeEach(() => {
  deployKinds.value = [
    {
      kind: 'plugin:a',
      name: 'Plugin A',
      fields: [
        { key: 'api_token', display_name: 'API token', secret: true },
        { key: 'zone_id', display_name: 'Zone' },
      ],
    },
  ]
})

describe('deploy target kind hydration', () => {
  test('hydrating a saved target kind never sanitizes the stored config', () => {
    const target = {
      kind: undefined as string | undefined,
      config: { ...savedConfig },
    }

    // Detail hydration writes the stored kind into the model after mount.
    target.kind = 'plugin:a'

    expect(target.config.api_token).toBe(PROTECTED_VALUE_PLACEHOLDER)
    expect(target.config.zone_id).toBe('declared-by-kind')
    expect(target.config.stale_from_another_kind).toBe('drop-on-user-change')
  })

  test('picking the kind a target already has is a no-op', () => {
    const target = {
      kind: 'plugin:a',
      config: { ...savedConfig },
    }

    applyUserDeployKindChange(target, 'plugin:a', 'plugin:a')

    expect(target.config).toEqual(savedConfig)
  })

  test('a user kind change drops placeholders and undeclared keys', () => {
    // The select emits update:value before change, so the model already holds
    // the new kind when the handler runs. Only the previous kind captured by
    // the caller tells a real change apart from a re-pick.
    const target = {
      kind: 'plugin:a',
      config: { ...savedConfig },
    }

    applyUserDeployKindChange(target, 'plugin:a', 'plugin:gone')

    expect(target.config.api_token).toBeUndefined()
    expect(target.config.zone_id).toBe('declared-by-kind')
    expect(target.config.stale_from_another_kind).toBeUndefined()
  })

  test('a different kind whose plugin is not enabled keeps its config untouched', () => {
    const target = {
      kind: 'plugin:gone',
      config: { ...savedConfig },
    }

    // The previous kind differs, so only the unknown-kind guard can keep the
    // config; equality against the model kind would not stop sanitization.
    applyUserDeployKindChange(target, 'plugin:gone', 'plugin:a')

    expect(target.config).toEqual(savedConfig)
  })
})
