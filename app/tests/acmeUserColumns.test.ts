import type { VNode } from 'vue'
import type { AcmeUser } from '../src/api/acme_user'
import { Alert, Button, InputPassword } from 'antdv-next'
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
const { hasNewCaDir } = await import('../src/views/certificate/acmeUserEab')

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

describe('EAB credentials when the CA directory of a stored user changes', () => {
  const CA = 'https://ca.example.com/directory'
  const OTHER_CA = 'https://other.example.com/directory'

  function storedUser(changes: Partial<AcmeUser> = {}) {
    return {
      id: 3,
      ca_dir: CA,
      eab_key_id: REDACTED,
      eab_hmac_key: REDACTED,
      ...changes,
    } as AcmeUser
  }

  /** Draws both fields, as the form does after every change. */
  function draw(formData: AcmeUser) {
    const nodes = (['eab_key_id', 'eab_hmac_key'] as const)
      .map(key => renderEabColumn(key, { formData, mode: 'edit' }))
    const children = nodes.flatMap(node => Array.isArray(node.children)
      ? node.children as VNode[]
      : [node])
    return {
      notice: children.find(node => node?.type === Alert),
      inputs: children.filter(node => node?.type === InputPassword),
      sensitive: children.filter(node => node?.type === SensitiveInput),
    }
  }

  test('asks for them again, in blank fields that need no reveal', () => {
    const formData = storedUser()
    expect(draw(formData)).toMatchObject({ notice: undefined, inputs: [] })

    formData.ca_dir = OTHER_CA
    const { notice, inputs, sensitive } = draw(formData)
    expect(notice?.props?.type).toBe('warning')
    expect(sensitive).toHaveLength(0)
    expect(inputs.map(input => input.props?.value)).toEqual(['', ''])
    // Saving now sends the placeholder, which the server refuses.
    expect(formData.eab_key_id).toBe(REDACTED)
  })

  test('stops asking once both are entered, not just one', () => {
    const formData = storedUser()
    draw(formData)
    formData.ca_dir = OTHER_CA
    const enter = (index: number, value: string) =>
      (draw(formData).inputs[index].props?.['onUpdate:value'] as (value: string) => void)(value)

    enter(0, 'new-kid')
    expect(draw(formData).notice?.props?.type).toBe('warning')
    enter(1, 'new-hmac')
    expect(draw(formData).notice).toBeUndefined()
    expect(formData).toMatchObject({ eab_key_id: 'new-kid', eab_hmac_key: 'new-hmac' })
  })

  test('clears both with one button and says so', () => {
    const formData = storedUser()
    draw(formData)
    formData.ca_dir = ''
    const button = draw(formData).notice?.props?.action as VNode
    expect(button.type).toBe(Button)
    ;(button.props?.onClick as () => void)()

    expect(formData).toMatchObject({ eab_key_id: '', eab_hmac_key: '' })
    expect(draw(formData).notice?.props?.type).toBe('info')
  })

  test('keeps them again when the CA directory is changed back', () => {
    const formData = storedUser()
    draw(formData)
    formData.ca_dir = OTHER_CA
    draw(formData)
    // Entered for the other CA only.
    formData.eab_key_id = 'other-kid'
    formData.eab_hmac_key = ''
    formData.ca_dir = CA
    const { notice, sensitive } = draw(formData)
    expect(notice).toBeUndefined()
    expect(sensitive.map(field => field.props?.modelValue)).toEqual([REDACTED, REDACTED])
  })

  test('does not take a revealed credential for one of the new CA', async () => {
    const formData = storedUser()
    for (const field of draw(formData).sensitive) {
      const value = await (field.props?.resolve as () => Promise<string>)()
      ;(field.props?.['onUpdate:modelValue'] as (value: string) => void)(value)
    }
    expect(formData.eab_key_id).toBe('stored-kid-3')

    formData.ca_dir = OTHER_CA
    expect(draw(formData).notice?.props?.type).toBe('warning')
    expect(formData).toMatchObject({ eab_key_id: REDACTED, eab_hmac_key: REDACTED })

    // Entering the same value on purpose is left alone.
    formData.eab_key_id = 'stored-kid-3'
    draw(formData)
    expect(formData.eab_key_id).toBe('stored-kid-3')
  })

  test('tells a new CA directory from the stored one', () => {
    // Stored before it was checked: it must not get in the way of a rename.
    const formData = storedUser({ ca_dir: 'ca.example.com/directory' })
    draw(formData)
    expect(hasNewCaDir(formData)).toBe(false)
    formData.ca_dir = 'other.example.com'
    expect(hasNewCaDir(formData)).toBe(true)
    expect(hasNewCaDir({ ca_dir: 'ca.example.com' } as AcmeUser)).toBe(true)
  })

  test('says nothing for a user without stored credentials', () => {
    const formData = storedUser({ eab_key_id: '', eab_hmac_key: '' })
    draw(formData)
    formData.ca_dir = OTHER_CA
    expect(draw(formData)).toMatchObject({ notice: undefined, inputs: [] })
  })

  test('asks for them when no CA directory is stored', () => {
    expect(draw(storedUser({ ca_dir: '' })).notice?.props?.type).toBe('warning')
  })
})
