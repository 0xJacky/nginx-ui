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
const NOT_COPIED = 'Not copied: the value changed before it was revealed'
const placeholder = PROTECTED_VALUE_PLACEHOLDER

const calls = { twoFA: 0, reveal: 0 }
const copied: string[] = []
// What the server returns once the user has passed 2FA.
let storedValue = ''

// The race tests hold each 2FA prompt and each reveal request until they
// release it, the way the user types the code or the server answers.
type Step = '2FA' | 'request'
let holding = false
const held: { step: Step, release: () => void, fail: (error: Error) => void }[] = []
// The toasts the field shows.
const messages: { type: 'success' | 'warning' | 'error', text: string }[] = []

async function hold(step: Step) {
  if (!holding)
    return
  const { promise, resolve, reject } = Promise.withResolvers<void>()
  held.push({ step, release: resolve, fail: reject })
  await promise
}

mock.module('@/api/settings', () => ({
  PROTECTED_VALUE_PLACEHOLDER: placeholder,
  default: {
    get_protected_value: async () => {
      calls.reveal++
      // The answer is what was stored when the request went out.
      const value = storedValue
      await hold('request')
      return { value }
    },
  },
}))
mock.module('@/components/TwoFA', () => ({
  use2FAModal: () => ({
    open: async () => {
      calls.twoFA++
      await hold('2FA')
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
      success: (text: string) => messages.push({ type: 'success', text }),
      warning: (text: string) => messages.push({ type: 'warning', text }),
      error: (text: string) => messages.push({ type: 'error', text }),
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

async function release(step: Step) {
  const next = held.shift()
  expect(next?.step).toBe(step)
  next!.release()
  await flush()
}

// Settles the newest held step, leaving older ones pending.
async function releaseLast(step: Step) {
  const last = held.pop()
  expect(last?.step).toBe(step)
  last!.release()
  await flush()
}

// The user cancels the 2FA prompt, or the request fails.
async function fail(step: Step) {
  const next = held.shift()
  expect(next?.step).toBe(step)
  next!.fail(new Error(`${step} failed`))
  await flush()
}

// Releases the held 2FA prompt and then the request it starts, if any.
async function releaseReveal() {
  while (held.length)
    await release(held[0].step)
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

const nodeSource: Source = {
  name: 'resolve from the server (node)',
  props: () => ({
    resolve: async () => {
      calls.reveal++
      const value = storedValue
      await hold('request')
      return value
    },
  }),
}

// The two ways a call site fetches the stored value from the server.
const sources: Source[] = [
  {
    name: 'settings path (OpenAI token)',
    props: () => ({ path: 'openai.token' }),
  },
  nodeSource,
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

type Link = 'Copy' | 'Show' | 'Hide' | 'Loading...'

interface MountOptions {
  // Key the field by the record id, as the node form does: its stored
  // secrets all come back as the same redacted value.
  keyed?: boolean
}

async function mountField(source: Source, initial: string, options: MountOptions = {}) {
  // The parent owns the value, like a settings object or a curd form.
  const form = reactive({
    value: initial,
    open: true,
    id: 1,
    title: '',
  })
  const renders: Rendered[] = []
  // Every value the field hands to the parent.
  const emitted: string[] = []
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
    render: () => {
      // Lets a test re-render the parent without touching the bound value.
      void form.title
      return form.open
        ? h(SensitiveInput, {
            ...(options.keyed
              ? { key: form.id }
              : {}),
            'modelValue': form.value,
            'onUpdate:modelValue': (value: string) => {
              emitted.push(value)
              form.value = value
            },
            ...source.props(form),
          })
        : null
    },
  })
  app.config.globalProperties.$gettext = (message: string) => message
  app.config.warnHandler = () => {}
  app.component('AInput', AInput)
  app.component('ASpace', (_: unknown, { slots }: { slots: Record<string, () => unknown> }) => slots.default())
  app.mount(root)
  unmounts.push(() => app.unmount())
  await flush()

  const links = () => findAll(root, node => node.tag === 'a').map(node => node.text)

  function clickLink(label: Link) {
    const link = findAll(root, node => node.tag === 'a' && node.text === label)[0]
    if (!link)
      throw new Error(`no "${label}" link, the field shows ${links()}`)
    return (link.props.onClick as (event: unknown) => unknown)({
      preventDefault() {},
      stopPropagation() {},
    })
  }

  // What a click's handler rejected with, as Vue would log it.
  const errors: unknown[] = []

  return {
    form,
    renders,
    emitted,
    errors,
    links,
    async click(label: Link) {
      await clickLink(label)
      await flush()
    },
    // Clicks without waiting for what the click started, such as a reveal
    // held at the 2FA prompt.
    async press(label: Link) {
      Promise.resolve(clickLink(label)).catch(error => errors.push(error))
      await flush()
    },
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
  holding = false
  held.length = 0
  messages.length = 0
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

// A reveal waits for the 2FA prompt and then for the request. Whatever
// changes the bound value meanwhile, such as the modal switching to another
// record, makes the result belong to a value the field no longer shows.

// What revealing record A shows: the server's secret, or for the form-value
// source the value the form already holds.
const raceSources = [
  ...sources.map(source => ({ ...source, revealed: 'A-real' })),
  { ...formValueSource, revealed: 'A-stored' },
]

describe.each(raceSources)('SensitiveInput under v-model, reveal pending, $name', source => {
  beforeEach(() => {
    holding = true
    storedValue = 'A-real'
  })

  test('the reveal still lands when the value has not changed meanwhile', async () => {
    const field = await mountField(source, 'A-stored')
    await field.press('Show')
    expect(field.state()).toEqual({ value: HIDDEN, readonly: true, model: 'A-stored' })
    expect(field.links()).toEqual(['Copy', 'Loading...'])

    // The parent re-renders and writes the same value back: still record A.
    field.form.title = 'Edit A'
    field.form.value = 'A-stored'
    await flush()
    await releaseReveal()
    expect(field.state()).toEqual({ value: source.revealed, readonly: false, model: source.revealed })
    expect(field.links()).toEqual(['Copy', 'Hide'])

    await field.type(`${source.revealed}-2`)
    expect(field.state()).toEqual({ value: `${source.revealed}-2`, readonly: false, model: `${source.revealed}-2` })
    expect(calls).toEqual({ twoFA: 1, reveal: 1 })
  })

  test('Show clicked again and Copy while the reveal is pending share it', async () => {
    const field = await mountField(source, 'A-stored')
    await field.press('Show')
    await field.press('Loading...')
    await field.press('Copy')
    await releaseReveal()

    expect(field.state()).toEqual({ value: source.revealed, readonly: false, model: source.revealed })
    expect(copied).toEqual([source.revealed])
    expect(messages).toStrictEqual([
      { type: 'success', text: 'Copied' },
    ])
    expect(calls).toEqual({ twoFA: 1, reveal: 1 })
  })

  test('a cancelled 2FA prompt leaves the loading state, and Show asks again', async () => {
    const field = await mountField(source, 'A-stored')
    await field.press('Show')
    await fail('2FA')
    expect(field.links()).toEqual(['Copy', 'Show'])
    expect(field.state()).toEqual({ value: HIDDEN, readonly: true, model: 'A-stored' })
    expect(field.errors).toHaveLength(1)

    // Cancelling is the user's own choice: Copy says nothing more.
    await field.press('Copy')
    await fail('2FA')
    expect(field.links()).toEqual(['Copy', 'Show'])
    expect(field.errors).toHaveLength(2)
    expect(copied).toStrictEqual([])
    expect(messages).toStrictEqual([])

    await field.press('Show')
    await releaseReveal()
    expect(field.state()).toEqual({ value: source.revealed, readonly: false, model: source.revealed })
    expect(calls).toEqual({ twoFA: 3, reveal: 1 })
  })

  test('a Copy dropped while the 2FA prompt is open says it did not copy', async () => {
    const field = await mountField(source, 'A-stored')
    await field.press('Copy')

    storedValue = 'B-real'
    field.form.value = 'B-stored'
    await flush()
    await releaseReveal()

    expect(copied).toStrictEqual([])
    expect(messages).toStrictEqual([
      { type: 'warning', text: NOT_COPIED },
    ])
    expect(field.state()).toEqual({ value: HIDDEN, readonly: true, model: 'B-stored' })
    expect(field.emitted).toEqual([])
  })

  test('a value replaced while the 2FA prompt is open stays locked', async () => {
    const field = await mountField(source, 'A-stored')
    await field.press('Show')

    // The modal switches to record B before the user has typed the code.
    field.renders.length = 0
    storedValue = 'B-real'
    field.form.value = 'B-stored'
    await flush()
    await releaseReveal()

    expect(field.state()).toEqual({ value: HIDDEN, readonly: true, model: 'B-stored' })
    expect(field.renders.every(render => render.readonly && render.value === HIDDEN)).toBe(true)
    expect(field.emitted).toEqual([])
    expect(field.links()).toEqual(['Copy', 'Show'])
    expect(messages).toStrictEqual([])

    // Record B is revealed on its own.
    const revealedB = source.revealed.replace('A', 'B')
    await field.press('Show')
    await releaseReveal()
    expect(field.state()).toEqual({ value: revealedB, readonly: false, model: revealedB })
  })
})

describe.each(sources)('SensitiveInput under v-model, request pending, $name', source => {
  beforeEach(() => {
    holding = true
    storedValue = 'A-real'
  })

  test('switching records while the request is pending drops the old secret', async () => {
    const field = await mountField(source, 'A-stored')
    await field.press('Show')
    await release('2FA')

    // The request for record A is on its way when the modal switches to B.
    field.renders.length = 0
    storedValue = 'B-real'
    field.form.value = 'B-stored'
    await flush()
    await release('request')

    expect(field.state()).toEqual({ value: HIDDEN, readonly: true, model: 'B-stored' })
    expect(field.renders.every(render => render.readonly && render.value === HIDDEN)).toBe(true)
    expect(field.emitted).toEqual([])
    expect(field.links()).toEqual(['Copy', 'Show'])
    expect(messages).toStrictEqual([])

    await field.press('Show')
    await releaseReveal()
    expect(field.state()).toEqual({ value: 'B-real', readonly: false, model: 'B-real' })
    expect(field.emitted).toEqual(['B-real'])
    expect(calls).toEqual({ twoFA: 2, reveal: 2 })
  })

  test('a failed request leaves the loading state, and Show starts a new reveal', async () => {
    const field = await mountField(source, 'A-stored')
    await field.press('Show')
    await release('2FA')
    await fail('request')

    expect(field.links()).toEqual(['Copy', 'Show'])
    expect(field.state()).toEqual({ value: HIDDEN, readonly: true, model: 'A-stored' })
    expect(field.errors).toHaveLength(1)
    expect(field.emitted).toEqual([])

    // Copy starts a new reveal too, and Show then needs none.
    await field.press('Copy')
    await releaseReveal()
    expect(copied).toEqual(['A-real'])
    expect(field.state()).toEqual({ value: HIDDEN, readonly: true, model: 'A-real' })

    await field.press('Show')
    expect(field.state()).toEqual({ value: 'A-real', readonly: false, model: 'A-real' })
    expect(calls).toEqual({ twoFA: 2, reveal: 2 })
  })

  test('a request that never answers is left behind when the record changes', async () => {
    const field = await mountField(source, 'A-stored')
    await field.press('Show')
    await release('2FA')

    // While the request is in flight for the same record, a click joins it.
    await field.press('Loading...')
    expect(field.links()).toEqual(['Copy', 'Loading...'])
    expect(calls).toEqual({ twoFA: 1, reveal: 1 })

    // Record A's request never answers. Record B starts a reveal of its own.
    storedValue = 'B-real'
    field.form.value = 'B-stored'
    await flush()
    expect(field.links()).toEqual(['Copy', 'Show'])

    await field.press('Show')
    await releaseLast('2FA')
    await releaseLast('request')
    expect(field.state()).toEqual({ value: 'B-real', readonly: false, model: 'B-real' })
    expect(field.emitted).toEqual(['B-real'])
    expect(calls).toEqual({ twoFA: 2, reveal: 2 })
    expect(held.map(entry => entry.step)).toEqual(['request'])
  })

  test('a value cleared while the request is pending keeps what the user types', async () => {
    const field = await mountField(source, 'A-stored')
    await field.press('Show')
    await release('2FA')

    // The modal resets the form: the empty field is editable at once.
    field.form.value = ''
    await flush()
    expect(field.state()).toEqual({ value: '', readonly: false, model: '' })
    await field.type('typed')
    await release('request')

    expect(field.state()).toEqual({ value: 'typed', readonly: false, model: 'typed' })
    expect(field.emitted).toEqual(['typed'])
  })

  test('the old reveal does not cut short the one started for the next record', async () => {
    const field = await mountField(source, 'A-stored')
    await field.press('Show')
    await release('2FA')
    storedValue = 'B-real'
    field.form.value = 'B-stored'
    await flush()

    // Record B's reveal starts while record A's request is still pending.
    await field.press('Show')
    await release('request')
    expect(field.state()).toEqual({ value: HIDDEN, readonly: true, model: 'B-stored' })
    expect(field.links()).toEqual(['Copy', 'Loading...'])

    await field.press('Loading...')
    await releaseReveal()
    expect(field.state()).toEqual({ value: 'B-real', readonly: false, model: 'B-real' })
    expect(field.emitted).toEqual(['B-real'])
    expect(calls).toEqual({ twoFA: 2, reveal: 2 })
  })

  test('Copy while switching records copies nothing', async () => {
    const field = await mountField(source, 'A-stored')
    await field.press('Copy')
    await release('2FA')

    storedValue = 'B-real'
    field.form.value = 'B-stored'
    await flush()
    await release('request')

    expect(copied).toStrictEqual([])
    expect(messages).toStrictEqual([
      { type: 'warning', text: NOT_COPIED },
    ])
    expect(field.state()).toEqual({ value: HIDDEN, readonly: true, model: 'B-stored' })
    expect(field.emitted).toEqual([])
  })
})

describe('SensitiveInput keyed by record, as in the node form', () => {
  test('a switch to a record with the same redacted value drops the pending reveal', async () => {
    holding = true
    storedValue = 'node-1-secret'
    const field = await mountField(nodeSource, placeholder, { keyed: true })
    await field.press('Show')
    await release('2FA')

    // The modal loads node 2 while node 1's secret is on its way. Both come
    // back as the redacted value, so only the key tells them apart.
    field.renders.length = 0
    storedValue = 'node-2-secret'
    field.form.id = 2
    await flush()
    await release('request')

    expect(field.state()).toEqual({ value: HIDDEN, readonly: true, model: placeholder })
    expect(field.renders.every(render => render.readonly && render.value === HIDDEN)).toBe(true)
    expect(field.emitted).toEqual([])

    await field.press('Show')
    await releaseReveal()
    expect(field.state()).toEqual({ value: 'node-2-secret', readonly: false, model: 'node-2-secret' })
  })

  test('Copy pending when the form moves to another node copies nothing', async () => {
    holding = true
    storedValue = 'node-1-secret'
    const field = await mountField(nodeSource, placeholder, { keyed: true })
    await field.press('Copy')
    await release('2FA')

    storedValue = 'node-2-secret'
    field.form.id = 2
    await flush()
    await release('request')

    expect(copied).toStrictEqual([])
    expect(messages).toStrictEqual([
      { type: 'warning', text: NOT_COPIED },
    ])
    expect(field.state()).toEqual({ value: HIDDEN, readonly: true, model: placeholder })
    expect(field.emitted).toEqual([])
  })
})
