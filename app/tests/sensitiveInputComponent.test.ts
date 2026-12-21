import type { Component } from 'vue'
import { readFileSync } from 'node:fs'
import { compileScript, parse } from '@vue/compiler-sfc'
import { plugin, Transpiler } from 'bun'
import { afterEach, beforeEach, describe, expect, mock, test } from 'bun:test'
import { createRenderer, defineComponent, h, nextTick, reactive } from 'vue'
import { PROTECTED_VALUE_PLACEHOLDER } from '../src/api/settings'

// These tests mount the real SensitiveInput.vue under a parent that binds it
// with v-model, as every call site does. Under v-model, defineModel only
// emits update:modelValue: the new value comes back as a prop when the parent
// re-renders on the next flush. A plain ref (sensitiveInput.test.ts) updates
// synchronously and cannot show what that round trip does to the field.

const HIDDEN = 'Sensitive value hidden'
const placeholder = PROTECTED_VALUE_PLACEHOLDER

const calls = { twoFA: 0, reveal: 0 }
const copied: string[] = []
// What the server returns once the user has passed 2FA.
let storedValue = ''

mock.module('@/api/settings', () => ({
  PROTECTED_VALUE_PLACEHOLDER: placeholder,
  default: {
    get_protected_value: async () => {
      calls.reveal++
      return { value: storedValue }
    },
  },
}))
mock.module('@/components/TwoFA', () => ({
  use2FAModal: () => ({
    open: async () => {
      calls.twoFA++
    },
  }),
}))
mock.module('@/lib/helper', () => ({
  copyText: async (value: string) => {
    copied.push(value)
  },
}))

Object.assign(globalThis, {
  $gettext: (message: string) => message,
  useGlobalApp: () => ({
    message: {
      success() {},
      error() {},
    },
  }),
})

// Run the real component, compiled the way the build does it.
plugin({
  name: 'vue-sfc',
  setup(build) {
    build.onLoad({ filter: /\.vue$/ }, ({ path }) => {
      const { descriptor } = parse(readFileSync(path, 'utf8'), { filename: path })
      const { content } = compileScript(descriptor, { id: path, inlineTemplate: true })
      return {
        contents: new Transpiler({ loader: 'ts' }).transformSync(content),
        loader: 'js',
      }
    })
  },
})

interface FakeNode {
  tag: string
  text: string
  props: Record<string, unknown>
  parent: FakeNode | null
  children: FakeNode[]
}

function createNode(tag = ''): FakeNode {
  return {
    tag,
    text: '',
    props: {},
    parent: null,
    children: [],
  }
}

// A renderer without a DOM that keeps the props and text it is given.
const { createApp } = createRenderer<FakeNode, FakeNode>({
  createElement: tag => createNode(tag),
  createText: text => ({
    ...createNode('#text'),
    text,
  }),
  createComment: () => createNode('#comment'),
  setText(node, text) { node.text = text },
  setElementText(node, text) { node.text = text },
  patchProp(node, key, _prev, next) { node.props[key] = next },
  parentNode: node => node.parent,
  nextSibling: node => node.parent?.children[node.parent.children.indexOf(node) + 1] ?? null,
  insert(node, parent, anchor) {
    node.parent = parent
    parent.children.splice(anchor
      ? parent.children.indexOf(anchor)
      : parent.children.length, 0, node)
  },
  remove(node) {
    node.parent?.children.splice(node.parent.children.indexOf(node), 1)
    node.parent = null
  },
})

function findAll(node: FakeNode, match: (node: FakeNode) => boolean, found: FakeNode[] = []) {
  if (match(node))
    found.push(node)
  node.children.forEach(child => findAll(child, match, found))
  return found
}

// Lets the reveal promises settle and Vue flush the parent and the field.
async function flush() {
  for (let round = 0; round < 5; round++) {
    await nextTick()
    await new Promise(resolve => setTimeout(resolve))
  }
}

const SensitiveInput: Component = (await import('../src/components/SensitiveString/SensitiveInput.vue')).default

interface Rendered {
  value: string
  readonly: boolean
}

interface Source {
  name: string
  props: (form: { value: string }) => Record<string, unknown>
}

// The two ways a call site fetches the stored value from the server.
const sources: Source[] = [
  {
    name: 'settings path (OpenAI token)',
    props: () => ({ path: 'openai.token' }),
  },
  {
    name: 'resolve from the server (node)',
    props: () => ({
      resolve: async () => {
        calls.reveal++
        return storedValue
      },
    }),
  },
]

// The ACME user and external notify forms already hold the value: their
// reveal returns the form's own value, so it writes back what the model has.
const formValueSource: Source = {
  name: 'resolve from the form (ACME user, external notify)',
  props: form => ({
    resolve: async () => {
      calls.reveal++
      return form.value
    },
  }),
}

const unmounts: (() => void)[] = []

async function mountField(source: Source, initial: string) {
  // The parent owns the value, like a settings object or a curd form.
  const form = reactive({ value: initial, open: true })
  const renders: Rendered[] = []
  let input!: { props: Rendered, emit: (event: 'update:value', value: string) => void }

  // Stands in for the antdv-next input: records what the field renders.
  const AInput = defineComponent({
    props: {
      value: String,
      readonly: Boolean,
      placeholder: String,
      classes: Object,
    },
    emits: ['update:value'],
    setup(props, { emit, slots }) {
      input = { props: props as Rendered, emit }
      return () => {
        renders.push({ value: props.value ?? '', readonly: props.readonly })
        return h('input', null, slots.suffix?.())
      }
    },
  })

  const root = createNode('root')
  const app = createApp({
    // What `<SensitiveInput v-if="form.open" v-model="form.value" />` compiles to.
    render: () => form.open
      ? h(SensitiveInput, {
          'modelValue': form.value,
          'onUpdate:modelValue': (value: string) => {
            form.value = value
          },
          ...source.props(form),
        })
      : null,
  })
  app.config.globalProperties.$gettext = (message: string) => message
  app.config.warnHandler = () => {}
  app.component('AInput', AInput)
  app.component('ASpace', (_: unknown, { slots }: { slots: Record<string, () => unknown> }) => slots.default())
  app.mount(root)
  unmounts.push(() => app.unmount())
  await flush()

  async function click(label: 'Copy' | 'Show' | 'Hide') {
    const link = findAll(root, node => node.tag === 'a' && node.text === label)[0]
    if (!link)
      throw new Error(`no "${label}" link, the field shows ${findAll(root, node => node.tag === 'a').map(node => node.text)}`)
    await (link.props.onClick as (event: unknown) => unknown)({
      preventDefault() {},
      stopPropagation() {},
    })
    await flush()
  }

  return {
    form,
    renders,
    click,
    // One keystroke: the input emits its whole new value.
    async type(value: string) {
      input.emit('update:value', value)
      await flush()
    },
    emitInput(value: string) {
      input.emit('update:value', value)
    },
    state: () => ({
      value: input.props.value,
      readonly: input.props.readonly,
      model: form.value,
    }),
  }
}

beforeEach(() => {
  calls.twoFA = 0
  calls.reveal = 0
  copied.length = 0
  storedValue = ''
})

afterEach(() => {
  unmounts.splice(0).forEach(unmount => unmount())
})

describe.each(sources)('SensitiveInput under v-model, $name', source => {
  test('typing several characters into an empty field keeps it editable', async () => {
    storedValue = 'stored-on-server'
    const field = await mountField(source, '')
    expect(field.state()).toEqual({ value: '', readonly: false, model: '' })

    for (const value of ['k', 'ki', 'kid', 'kid-1']) {
      await field.type(value)
      expect(field.state()).toEqual({ value, readonly: false, model: value })
    }
    expect(calls).toEqual({ twoFA: 0, reveal: 0 })
  })

  test('typing after revealing a stored value keeps it editable', async () => {
    for (const initial of ['stored-secret', placeholder]) {
      calls.twoFA = 0
      storedValue = 'real-secret'
      const field = await mountField(source, initial)
      expect(field.state()).toEqual({ value: HIDDEN, readonly: true, model: initial })

      await field.click('Show')
      expect(field.state()).toEqual({ value: 'real-secret', readonly: false, model: 'real-secret' })
      expect(calls.twoFA).toBe(1)

      for (const value of ['real-secret-', 'real-secret-2', 'real-secret-23']) {
        await field.type(value)
        expect(field.state()).toEqual({ value, readonly: false, model: value })
      }
      await field.type('')
      expect(field.state()).toEqual({ value: '', readonly: false, model: '' })
      expect(calls.twoFA).toBe(1)
    }
  })

  test('revealing an empty stored value leaves the field editable after one Show', async () => {
    // The server redacts the OpenAI token even when it is empty.
    storedValue = ''
    const field = await mountField(source, placeholder)
    expect(field.state()).toEqual({ value: HIDDEN, readonly: true, model: placeholder })

    await field.click('Show')
    expect(field.state()).toEqual({ value: '', readonly: false, model: '' })
    expect(calls.twoFA).toBe(1)

    for (const value of ['s', 'sk', 'sk-1']) {
      await field.type(value)
      expect(field.state()).toEqual({ value, readonly: false, model: value })
    }
    expect(calls.twoFA).toBe(1)
  })

  test('hiding and showing again keeps what the user typed', async () => {
    storedValue = 'stored-on-server'
    const field = await mountField(source, '')
    for (const value of ['n', 'ne', 'new'])
      await field.type(value)

    await field.click('Hide')
    expect(field.state()).toEqual({ value: HIDDEN, readonly: true, model: 'new' })
    await field.click('Show')
    expect(field.state()).toEqual({ value: 'new', readonly: false, model: 'new' })
    expect(calls).toEqual({ twoFA: 0, reveal: 0 })

    // The same after a reveal: Show must not fetch the stored value again.
    const revealed = await mountField(source, placeholder)
    await revealed.click('Show')
    await revealed.type('edited')
    await revealed.click('Hide')
    await revealed.click('Show')
    expect(revealed.state()).toEqual({ value: 'edited', readonly: false, model: 'edited' })
    expect(calls).toEqual({ twoFA: 1, reveal: 1 })
  })

  test('copying after a reveal does not ask for 2FA again', async () => {
    storedValue = 'real-secret'
    const field = await mountField(source, placeholder)

    await field.click('Show')
    await field.click('Copy')
    expect(copied).toEqual(['real-secret'])
    expect(calls.twoFA).toBe(1)

    await field.type('real-secret-2')
    await field.click('Copy')
    await field.click('Hide')
    await field.click('Copy')
    expect(copied).toEqual(['real-secret', 'real-secret-2', 'real-secret-2'])
    expect(calls).toEqual({ twoFA: 1, reveal: 1 })
  })

  test('copying a hidden value reveals it once and keeps it hidden', async () => {
    storedValue = 'real-secret'
    const field = await mountField(source, placeholder)

    await field.click('Copy')
    expect(field.state()).toEqual({ value: HIDDEN, readonly: true, model: 'real-secret' })
    await field.click('Copy')
    await field.click('Show')
    expect(copied).toEqual(['real-secret', 'real-secret'])
    expect(field.state()).toEqual({ value: 'real-secret', readonly: false, model: 'real-secret' })
    expect(calls).toEqual({ twoFA: 1, reveal: 1 })
  })

  test('a stored or redacted value is locked on the first render', async () => {
    for (const initial of ['stored-secret', placeholder]) {
      calls.twoFA = 0
      storedValue = 'real-secret'
      const field = await mountField(source, initial)
      expect(field.renders.length).toBeGreaterThan(0)
      expect(field.renders.every(render => render.readonly && render.value === HIDDEN)).toBe(true)

      // The lock is there to be lifted by the reveal, after which the value is editable.
      await field.click('Show')
      await field.type('real-secret-2')
      expect(field.state()).toEqual({ value: 'real-secret-2', readonly: false, model: 'real-secret-2' })
      expect(calls.twoFA).toBe(1)
    }
  })

  test('a value loaded after an empty mount is locked before it renders', async () => {
    for (const loaded of ['loaded-secret', placeholder]) {
      calls.twoFA = 0
      storedValue = 'real-secret'
      const field = await mountField(source, '')
      expect(field.state().readonly).toBe(false)

      await new Promise(resolve => setTimeout(resolve))
      field.form.value = loaded
      await flush()
      expect(field.renders.some(render => render.value === loaded)).toBe(false)
      expect(field.state()).toEqual({ value: HIDDEN, readonly: true, model: loaded })

      await field.click('Show')
      await field.type('real-secret-2')
      expect(field.state()).toEqual({ value: 'real-secret-2', readonly: false, model: 'real-secret-2' })
      expect(calls.twoFA).toBe(1)
    }
  })

  test('a value loaded right after a keystroke is still locked before it renders', async () => {
    const field = await mountField(source, '')

    field.emitInput('x')
    field.form.value = 'loaded-secret'
    await flush()
    expect(field.renders.some(render => render.value === 'loaded-secret')).toBe(false)
    expect(field.state()).toEqual({ value: HIDDEN, readonly: true, model: 'loaded-secret' })
  })

  test('a write the parent drops does not let a later load of that value through', async () => {
    const field = await mountField(source, '')

    // The parent puts its own value back in the same tick: no echo arrives.
    field.emitInput('x')
    field.form.value = ''
    await flush()
    expect(field.state()).toEqual({ value: '', readonly: false, model: '' })

    field.renders.length = 0
    field.form.value = 'x'
    await flush()
    expect(field.renders.some(render => render.value === 'x')).toBe(false)
    expect(field.state()).toEqual({ value: HIDDEN, readonly: true, model: 'x' })
  })

  test('switching records after a reveal locks the next record before it renders', async () => {
    storedValue = 'A-real'
    const field = await mountField(source, 'A-stored')
    await field.click('Show')
    expect(field.state().value).toBe('A-real')

    field.renders.length = 0
    storedValue = 'B-real'
    field.form.value = 'B-stored'
    await flush()
    expect(field.renders.some(render => render.value === 'B-stored' || render.value === 'A-real')).toBe(false)
    expect(field.state()).toEqual({ value: HIDDEN, readonly: true, model: 'B-stored' })

    // Record B needs its own reveal.
    await field.click('Copy')
    expect(copied).toEqual(['B-real'])
    expect(calls.twoFA).toBe(2)
    await field.click('Show')
    await field.type('B-real-2')
    expect(field.state()).toEqual({ value: 'B-real-2', readonly: false, model: 'B-real-2' })
    expect(calls.twoFA).toBe(2)
  })

  test('reopening the modal locks a value loaded after the reopen', async () => {
    storedValue = 'A-real'

    // A modal that keeps the field mounted: closing resets the form, reopening
    // loads the record again, here the very value revealed before.
    const kept = await mountField(source, 'A-stored')
    await kept.click('Show')
    await kept.type('A-real-edit')
    kept.form.value = ''
    await flush()
    expect(kept.state()).toEqual({ value: '', readonly: false, model: '' })
    kept.renders.length = 0
    kept.form.value = 'A-real-edit'
    await flush()
    expect(kept.renders.some(render => render.value === 'A-real-edit')).toBe(false)
    expect(kept.state()).toEqual({ value: HIDDEN, readonly: true, model: 'A-real-edit' })

    // A modal that destroys the field on close: the reopened field starts
    // from the reset form and the record arrives afterwards.
    const destroyed = await mountField(source, 'A-stored')
    await destroyed.click('Show')
    await destroyed.type('A-real-edit')
    destroyed.form.open = false
    destroyed.form.value = ''
    await flush()
    destroyed.form.open = true
    await flush()
    expect(destroyed.state()).toEqual({ value: '', readonly: false, model: '' })
    destroyed.renders.length = 0
    destroyed.form.value = 'A-stored'
    await flush()
    expect(destroyed.renders.some(render => render.value === 'A-stored')).toBe(false)
    expect(destroyed.state()).toEqual({ value: HIDDEN, readonly: true, model: 'A-stored' })

    await destroyed.click('Show')
    await destroyed.type('A-real-2')
    expect(destroyed.state()).toEqual({ value: 'A-real-2', readonly: false, model: 'A-real-2' })
  })
})

describe(`SensitiveInput under v-model, ${formValueSource.name}`, () => {
  test('reveal, typing, Hide and Show, and Copy need one 2FA', async () => {
    const field = await mountField(formValueSource, 'stored-kid')
    expect(field.state()).toEqual({ value: HIDDEN, readonly: true, model: 'stored-kid' })

    await field.click('Show')
    expect(field.state()).toEqual({ value: 'stored-kid', readonly: false, model: 'stored-kid' })
    for (const value of ['stored-kid2', 'stored-kid23']) {
      await field.type(value)
      expect(field.state()).toEqual({ value, readonly: false, model: value })
    }

    await field.click('Hide')
    await field.click('Show')
    await field.click('Copy')
    expect(copied).toEqual(['stored-kid23'])
    expect(field.state()).toEqual({ value: 'stored-kid23', readonly: false, model: 'stored-kid23' })
    expect(calls).toEqual({ twoFA: 1, reveal: 1 })
  })

  test('copying a hidden value reveals it once, and the next record locks again', async () => {
    const field = await mountField(formValueSource, 'A-kid')

    await field.click('Copy')
    await field.click('Copy')
    expect(copied).toEqual(['A-kid', 'A-kid'])
    expect(field.state()).toEqual({ value: HIDDEN, readonly: true, model: 'A-kid' })
    expect(calls.twoFA).toBe(1)

    field.renders.length = 0
    field.form.value = 'B-kid'
    await flush()
    expect(field.renders.some(render => render.value === 'B-kid')).toBe(false)
    expect(field.state()).toEqual({ value: HIDDEN, readonly: true, model: 'B-kid' })

    await field.click('Show')
    await field.type('B-kid2')
    expect(field.state()).toEqual({ value: 'B-kid2', readonly: false, model: 'B-kid2' })
    expect(calls.twoFA).toBe(2)
  })
})
