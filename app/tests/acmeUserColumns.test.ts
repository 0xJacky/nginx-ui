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

// The server answers stored EAB credentials as the redaction sentinel and
// reveals the real values through its own endpoint after 2FA.
const REDACTED = '__NGINX_UI_REDACTED__'
const getEab = mock((id: number) => Promise.resolve({
  eab_key_id: `stored-kid-${id}`,
  eab_hmac_key: `stored-hmac-${id}`,
}))

mock.module('../src/api/acme_user', () => ({
  default: { getEab },
}))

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
      eab_key_id: REDACTED,
      eab_hmac_key: REDACTED,
    } as AcmeUser

    for (const key of ['eab_key_id', 'eab_hmac_key'] as const) {
      const node = renderEabColumn(key, { formData: existingFormData, mode: 'edit' })
      expect(node.type).toBe(SensitiveInput)
      expect(node.props?.modelValue).toBe(REDACTED)
      expect(node.props?.placeholder).toBe('Leave blank for no change')

      const onUpdate = node.props?.['onUpdate:modelValue'] as (value: string) => void
      onUpdate(`updated-${key}`)
      expect(existingFormData[key]).toBe(`updated-${key}`)
    }
  })

  test('reveals stored EAB credentials through the server instead of the form value', async () => {
    getEab.mockClear()
    const formData = {
      id: 7,
      eab_key_id: REDACTED,
      eab_hmac_key: REDACTED,
    } as AcmeUser

    const kid = renderEabColumn('eab_key_id', { formData, mode: 'edit' })
    expect(await (kid.props?.resolve as () => Promise<string>)()).toBe('stored-kid-7')

    const hmac = renderEabColumn('eab_hmac_key', { formData, mode: 'edit' })
    expect(await (hmac.props?.resolve as () => Promise<string>)()).toBe('stored-hmac-7')

    // Every user's stored credential is the same redacted value, so the
    // field is keyed by the user to start afresh when the form moves on.
    expect(kid.key).toBe(7)
    expect(renderEabColumn('eab_key_id', {
      formData: { ...formData, id: 8 },
      mode: 'edit',
    }).key).toBe(8)

    expect(getEab).toHaveBeenCalledTimes(2)
    expect(getEab.mock.calls.map(([id]) => id)).toEqual([7, 7])
    // Revealing leaves the form alone: the field writes what it revealed.
    expect(formData.eab_key_id).toBe(REDACTED)
    expect(formData.eab_hmac_key).toBe(REDACTED)
  })

  test('creating an ACME user never asks the server to reveal anything', () => {
    getEab.mockClear()
    const formData = {} as AcmeUser
    for (const key of ['eab_key_id', 'eab_hmac_key'] as const) {
      const node = renderEabColumn(key, { formData, mode: 'add' })
      expect(node.type).toBe(InputPassword)
      expect(node.props?.resolve).toBeUndefined()
    }
    expect(getEab).not.toHaveBeenCalled()
  })
})
