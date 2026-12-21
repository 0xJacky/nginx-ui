import type { VNode } from 'vue'
import type { Node } from '../src/api/node'
import { InputPassword } from 'antdv-next'
import { describe, expect, mock, test } from 'bun:test'
import { h } from 'vue'
import * as vueJsx from 'vue/jsx-runtime'
import { PROTECTED_VALUE_PLACEHOLDER } from '../src/api/settings'

Object.assign(globalThis, {
  h,
  $gettext: (message: string) => message,
})

// Bun compiles JSX against React's runtime, the app against Vue's.
mock.module('react/jsx-dev-runtime', () => vueJsx)
mock.module('react/jsx-runtime', () => vueJsx)

const SensitiveInput = {
  name: 'SensitiveInput',
  props: ['modelValue', 'placeholder', 'resolve'],
  render: () => null,
}
const secretRequests: number[] = []

mock.module('../src/components/SensitiveString', () => ({ SensitiveInput }))
mock.module('../src/views/node/NodeAuthStatus.vue', () => ({
  default: {
    render: () => null,
  },
}))
mock.module('../src/api/node', () => ({
  default: {
    getSecret: async (id: number) => {
      secretRequests.push(id)
      return { value: `secret-${id}` }
    },
  },
}))

const { default: nodeColumns } = await import('../src/views/node/nodeColumns')

function renderSecretField(formData: Partial<Node>) {
  const column = nodeColumns.find(item => item.dataIndex === 'legacy_secret')
  const render = column?.edit?.type as (context: { formData: Partial<Node> }) => VNode
  return render({ formData })
}

describe('nodeColumns, node secret', () => {
  test('keys the secret input by the node, since every stored secret looks the same', async () => {
    const first = renderSecretField({ id: 1, legacy_secret: PROTECTED_VALUE_PLACEHOLDER })
    const second = renderSecretField({ id: 2, legacy_secret: PROTECTED_VALUE_PLACEHOLDER })

    // The bound value does not change between the two nodes: only the key
    // makes a switch re-create the field and drop a reveal still pending.
    expect(first.type).toBe(SensitiveInput)
    expect(second.type).toBe(SensitiveInput)
    expect(first.props?.modelValue).toBe(second.props?.modelValue)
    expect(first.key).toBe(1)
    expect(second.key).toBe(2)

    expect(await (first.props?.resolve as () => Promise<string>)()).toBe('secret-1')
    expect(await (second.props?.resolve as () => Promise<string>)()).toBe('secret-2')
    expect(secretRequests).toEqual([1, 2])
  })

  test('a node being added gets a plain password input', () => {
    const formData: Partial<Node> = {}
    const node = renderSecretField(formData)
    expect(node.type).toBe(InputPassword)
    expect(formData.legacy_secret).toBe('')
  })
})
