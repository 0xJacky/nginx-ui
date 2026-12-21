import type { VNode } from 'vue'
import type { AcmeUser } from '../src/api/acme_user'
import { InputPassword } from 'antdv-next'
import { describe, expect, mock, test } from 'bun:test'
import { h } from 'vue'
import * as vueJsx from 'vue/jsx-runtime'

Object.assign(globalThis, {
  h,
  $gettext: (message: string) => message,
})

// Bun compiles JSX against React's runtime, the app against Vue's.
mock.module('react/jsx-dev-runtime', () => vueJsx)
mock.module('react/jsx-runtime', () => vueJsx)

const SensitiveInput = {
  name: 'SensitiveInput',
  props: [
    'modelValue',
    'placeholder',
    'resolve',
    'onUpdate:modelValue',
  ],
  render: () => null,
}

mock.module('../src/components/SensitiveString', () => ({ SensitiveInput }))

const { acmeUserColumns } = await import('../src/views/certificate/acmeUserColumns')

type EabFieldKey = 'eab_key_id' | 'eab_hmac_key'

function renderEabColumn(key: EabFieldKey, context: { formData: AcmeUser, mode?: 'edit' | 'add' }) {
  const column = acmeUserColumns().find(item => item.dataIndex === key)
  const render = column?.edit?.type as ((ctx: { formData: AcmeUser, mode?: 'edit' | 'add' }) => VNode)
  return render(context)
}

describe('acmeUserColumns', () => {
  test('renders editable InputPassword for EAB fields when adding a new ACME user', () => {
    const formData = {} as AcmeUser

    for (const key of ['eab_key_id', 'eab_hmac_key'] as const) {
      const node = renderEabColumn(key, { formData, mode: 'add' })
      expect(node.type).toBe(InputPassword)
      expect(formData[key]).toBe('')
      expect(node.props?.placeholder).toBe('Leave blank if not required by your ACME provider')

      const onUpdate = node.props?.['onUpdate:value'] as (value: string) => void
      onUpdate(`value-${key}`)
      expect(formData[key]).toBe(`value-${key}`)
    }
  })

  test('renders SensitiveInput for EAB fields when editing an existing ACME user', async () => {
    const loadingFormData = {} as AcmeUser
    for (const key of ['eab_key_id', 'eab_hmac_key'] as const) {
      const node = renderEabColumn(key, { formData: loadingFormData, mode: 'edit' })
      expect(node.type).toBe(SensitiveInput)
    }

    const existingFormData = {
      id: 3,
      eab_key_id: 'kid-value',
      eab_hmac_key: 'hmac-value',
    } as AcmeUser

    for (const key of ['eab_key_id', 'eab_hmac_key'] as const) {
      const node = renderEabColumn(key, { formData: existingFormData, mode: 'edit' })
      expect(node.type).toBe(SensitiveInput)
      const resolve = node.props?.resolve as () => Promise<string>
      expect(await resolve()).toBe(existingFormData[key])

      const onUpdate = node.props?.['onUpdate:modelValue'] as (value: string) => void
      onUpdate(`updated-${key}`)
      expect(existingFormData[key]).toBe(`updated-${key}`)
    }
  })
})
