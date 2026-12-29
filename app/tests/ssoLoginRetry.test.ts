import type { Component } from 'vue'
import { readFileSync } from 'node:fs'
import { compileScript, parse } from '@vue/compiler-sfc'
import { plugin, Transpiler } from 'bun'
import { afterEach, beforeEach, describe, expect, mock, test } from 'bun:test'
import * as vue from 'vue'

// These tests mount the real Login.vue against a stand-in for the server and
// the cookie jar of the browser. The server ties a login to a cookie: the
// answer with the login address sets it, and the answer to the finished login
// clears it. The address on the button only works while its cookie is there.

type Kind = 'oidc' | 'casdoor'
type Call = `${Kind}_uri` | `${Kind}_login`

const statePrefix = { oidc: 'nginx-ui-oidc_', casdoor: 'nginx-ui-casdoor_' }

let cookies: Partial<Record<Kind, string>> = {}
let issued = 0
// Requests wait here until a test lets the server answer them.
let pending: { call: Call, answer: (result?: object | Error) => void }[] = []
let calls: Call[] = []

function send(call: Call, respond: () => object) {
  calls.push(call)
  const { promise, resolve, reject } = Promise.withResolvers<object>()
  pending.push({
    call,
    answer(result) {
      if (result instanceof Error)
        return reject(result)
      resolve({
        ...respond(),
        ...result,
      })
    },
  })
  return promise
}

function startLogin(kind: Kind) {
  return send(`${kind}_uri`, () => {
    const secret = `secret-${++issued}`
    cookies[kind] = secret
    return { uri: `https://idp.example.com/${kind}?state=${secret}` }
  })
}

function finishLogin(kind: Kind) {
  return send(`${kind}_login`, () => ({}))
}

const passwordLogin = mock<(name: string, password: string, otp: string, recoveryCode: string) => Promise<object>>()
const finishPasskey = mock<() => Promise<object>>()
const startAuthentication = mock<() => Promise<object>>()

mock.module('@simplewebauthn/browser', () => ({
  startAuthentication,
}))
mock.module('@/api/auth', () => ({
  default: {
    login: passwordLogin,
    finish_passkey_pre_auth: finishPasskey,
    get_oidc_uri: () => startLogin('oidc'),
    get_casdoor_uri: () => startLogin('casdoor'),
    oidc_login: () => finishLogin('oidc'),
    casdoor_login: () => finishLogin('casdoor'),
  },
}))

function stub(name: string) {
  return vue.defineComponent({
    name,
    render: () => null,
  })
}
const MFALogin = vue.defineComponent({
  emits: ['completed', 'cancel'],
  setup: (_, { emit }) => () => vue.h('button', {
    onClick: () => emit('cancel'),
  }, 'Cancel MFA'),
})
const router = {
  push: async () => {},
  replace: async () => {},
}
const user = {
  isLogin: false,
  login: mock(),
  passkeyLogin: mock(),
  fetchShortToken: async () => {},
  getCurrentUser: async () => {},
  markLanguageRestored() {},
}

mock.module('@/api/install', () => ({
  default: {
    get_lock: async () => ({ lock: true }),
  },
}))
mock.module('@/api/passkey', () => ({
  default: {
    get_config_status: async () => ({ status: false }),
  },
}))
mock.module('@/api/translations', () => ({
  default: async () => {},
}))
mock.module('@/components/DevDebugPanel', () => ({
  DevDebugPanel: stub('DevDebugPanel'),
}))
mock.module('@/components/ICP', () => ({
  default: stub('ICP'),
}))
mock.module('@/components/SetLanguage', () => ({
  default: stub('SetLanguage'),
}))
mock.module('@/components/SwitchAppearance', () => ({
  default: stub('SwitchAppearance'),
}))
mock.module('@/components/TwoFA', () => ({
  default: stub('Authorization'),
}))
mock.module('@/components/TwoFA/MFALogin.vue', () => ({ default: MFALogin }))
mock.module('@/gettext', () => ({
  default: { current: 'en' },
}))
mock.module('@/lib/helper/dayjsLocale', () => ({
  loadDayjsLocale: async () => {},
}))
mock.module('@/pinia', () => ({
  useSettingsStore: () => ({}),
  useUserStore: () => user,
}))

const { computed, h, nextTick, reactive, ref, useTemplateRef, watch } = vue
const $gettext = (message: string) => message
Object.assign(globalThis, {
  computed,
  h,
  nextTick,
  reactive,
  ref,
  useTemplateRef,
  watch,
  $gettext,
  useGlobalApp: () => ({
    message: {
      success() {},
      error() {},
    },
  }),
  useRoute: () => ({ query: {} }),
  useRouter: () => router,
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

function createNode(tag: string, text = ''): FakeNode {
  return {
    tag,
    text,
    props: {},
    parent: null,
    children: [],
  }
}

// A renderer without a DOM that keeps the props and text it is given.
const { createApp } = vue.createRenderer<FakeNode, FakeNode>({
  createElement: tag => createNode(tag),
  createText: text => createNode('#text', text),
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

const Login: Component = (await import('../src/views/other/Login.vue')).default

type Slots = Record<string, () => unknown>
const slotOnly = (_: unknown, { slots }: { slots: Slots }) => slots.default?.()
const AForm = vue.defineComponent({
  setup(_, { slots, expose }) {
    expose({
      validate: async () => {},
      clearValidate() {},
    })
    return () => slots.default?.()
  },
})
// Types into the field of the recovery step.
let typeRecoveryCode: (value: string) => void
const AInput = vue.defineComponent({
  props: { placeholder: String },
  emits: ['update:value'],
  setup(props, { emit }) {
    return () => {
      if (props.placeholder === 'xxxxx-xxxxx')
        typeRecoveryCode = value => emit('update:value', value)
      return null
    }
  },
})
const AButton = (_: unknown, { slots }: { slots: Slots }) => h('button', null, slots.default?.() as string)

let root: FakeNode
let unmount = () => {}
const consoleError = console.error

async function flush() {
  for (let round = 0; round < 5; round++) {
    await nextTick()
    await new Promise(resolve => setTimeout(resolve))
  }
}

async function openPage(search = '') {
  Object.assign(globalThis, {
    window: {
      location: {
        search,
        pathname: '/',
        hash: '#/login',
        href: '',
      },
      history: {
        replaceState() {},
      },
    },
  })
  root = createNode('root')
  const app = createApp(Login)
  app.config.globalProperties.$gettext = $gettext
  app.config.warnHandler = () => {}
  for (const name of [
    'ALayout',
    'ALayoutContent',
    'AFormItem',
    'AFlex',
    'ADivider',
    'ASpaceCompact',
  ])
    app.component(name, slotOnly)
  app.component('AButton', AButton)
  app.component('AForm', AForm)
  app.component('AInput', AInput)
  app.mount(root)
  unmount = () => app.unmount()
  await flush()
}

/** Opens the page the way the provider leads back to it. */
function returnFromProvider(kind: Kind) {
  cookies[kind] = 'secret-of-the-finished-login'
  return openPage(`?code=code&state=${statePrefix[kind]}state`)
}

function textOf(node: FakeNode): string {
  return node.text + node.children.map(textOf).join('')
}

function findButton(label: string, node = root): FakeNode | undefined {
  if (node.tag === 'button' && textOf(node).trim() === label)
    return node
  for (const child of node.children) {
    const found = findButton(label, child)
    if (found)
      return found
  }
}

async function click(label: string) {
  const button = findButton(label)
  if (!button)
    throw new Error(`no "${label}" button`)
  const onClick = button.props.onClick as () => void
  onClick()
  await flush()
}

/** Answers every request of this kind that waits right now. */
async function answer(call: Call, result?: object | Error) {
  const answered = pending.filter(request => request.call === call)
  pending = pending.filter(request => request.call !== call)
  for (const request of answered) {
    // Whatever the outcome, this answer clears the cookie of the login.
    if (call === 'oidc_login')
      delete cookies.oidc
    if (call === 'casdoor_login')
      delete cookies.casdoor
    request.answer(result)
  }
  await flush()
}

const buttons = { oidc: 'OIDC Login', casdoor: 'SSO Login' }
const refusal = new Error('User not exist')

/** Clicks the button and checks that the login it starts can be finished. */
async function expectLoginCanStart(kind: Kind) {
  await click(buttons[kind])
  const secret = new URL(window.location.href).searchParams.get('state')
  expect(secret).toBe(cookies[kind] ?? 'State cookie not found')
}

beforeEach(() => {
  cookies = {}
  issued = 0
  pending = []
  calls = []
  user.login.mockClear()
  user.passkeyLogin.mockClear()
  passwordLogin.mockReset()
  finishPasskey.mockReset()
  startAuthentication.mockReset()
  // The page logs why a login failed.
  console.error = mock()
})
afterEach(() => {
  unmount()
  console.error = consoleError
})

for (const kind of ['oidc', 'casdoor'] as const) {
  const other = kind === 'oidc'
    ? 'casdoor'
    : 'oidc'

  describe(`login page after a ${kind} login`, () => {
    test('a refused login can be retried without a reload', async () => {
      await returnFromProvider(kind)
      // Fetching an address takes less time than finishing the login.
      await answer(`${kind}_uri`)
      await answer(`${kind}_login`, refusal)
      await answer(`${kind}_uri`)

      await expectLoginCanStart(kind)
    })

    test('an address whose cookie is gone is not offered', async () => {
      await returnFromProvider(kind)
      await answer(`${kind}_uri`)
      await answer(`${kind}_login`, refusal)

      expect(findButton('Login')).toBeDefined()
      expect(findButton(buttons[kind])).toBeUndefined()
    })

    test('the address is fetched once after a refusal, even without a result', async () => {
      await returnFromProvider(kind)
      calls = []
      await answer(`${kind}_login`, refusal)
      await answer(`${kind}_uri`, { uri: '' })

      expect(calls).toEqual([`${kind}_uri`])
      expect(findButton('Login')).toBeDefined()
      expect(findButton(buttons[kind])).toBeUndefined()
    })

    test('a login can start again after its second factor is cancelled', async () => {
      await returnFromProvider(kind)
      await answer(`${kind}_uri`)
      await answer(`${kind}_login`, { code: 197, pre_auth_id: 'ticket' })
      await click('Cancel MFA')
      await answer(`${kind}_uri`)

      await expectLoginCanStart(kind)
    })

    test('a login can start again when a slow second factor outlived the cookies', async () => {
      // The provider led back to the API, which sent the browser on to the page.
      await openPage('?mfa_pre_auth=ticket')
      await answer(`${kind}_uri`)
      cookies = {}
      await click('Cancel MFA')
      expect(findButton('Login')).toBeDefined()
      expect(findButton(buttons[kind])).toBeUndefined()
      await answer(`${kind}_uri`)

      await expectLoginCanStart(kind)
    })

    test('a successful login does not start another one', async () => {
      await returnFromProvider(kind)
      await answer(`${kind}_login`, { code: 200, token: 'token' })

      expect(user.login).toHaveBeenCalledWith('token')
      expect(calls).not.toContain(`${kind}_uri`)
    })

    test('the other provider can be used after a refusal', async () => {
      await returnFromProvider(kind)
      await answer(`${other}_uri`)
      await answer(`${kind}_login`, refusal)

      await expectLoginCanStart(other)
      expect(calls.filter(call => call === `${other}_uri`)).toHaveLength(1)
    })
  })
}

test('the login page offers both providers when it is opened', async () => {
  await openPage()
  expect(calls.toSorted()).toEqual(['casdoor_uri', 'oidc_uri'])
  await answer('oidc_uri')
  await answer('casdoor_uri')

  await expectLoginCanStart('oidc')
  await expectLoginCanStart('casdoor')
})

describe('login of an account whose only second factor is a passkey', () => {
  const dismissed = new Error('The operation either timed out or was not allowed.')

  function passkeyStep(hasRecoveryCodes: boolean) {
    return {
      code: 198,
      pre_auth_id: 'pre-auth',
      options: { publicKey: {} },
      recovery_codes_generated: hasRecoveryCodes || undefined,
    }
  }

  test('a recovery code replaces a passkey that cannot be used', async () => {
    passwordLogin.mockResolvedValueOnce(passkeyStep(true))
    startAuthentication.mockRejectedValueOnce(dismissed)
    await openPage()
    await click('Login')

    expect(findButton('Login')).toBeUndefined()
    passwordLogin.mockResolvedValueOnce({ code: 200, token: 'token' })
    typeRecoveryCode(' aaaaa-bbbbb ')
    await click('Recovery')

    expect(passwordLogin).toHaveBeenLastCalledWith('', '', '', 'aaaaa-bbbbb')
    expect(user.login).toHaveBeenCalledWith('token')
  })

  test('the passkey can be tried again', async () => {
    passwordLogin.mockResolvedValue(passkeyStep(true))
    startAuthentication.mockRejectedValueOnce(dismissed).mockResolvedValueOnce({ rawId: 'raw' })
    finishPasskey.mockResolvedValueOnce({ token: 'token' })
    await openPage()
    await click('Login')
    await click('Authenticate with a passkey')

    expect(passwordLogin).toHaveBeenLastCalledWith('', '', '', '')
    expect(user.passkeyLogin).toHaveBeenCalledWith('raw', 'token')
  })

  test('the step leads back to the form', async () => {
    passwordLogin.mockResolvedValueOnce(passkeyStep(true))
    startAuthentication.mockRejectedValueOnce(dismissed)
    await openPage()
    await click('Login')
    await click('Back to sign in')
    expect(findButton('Login')).toBeDefined()
  })

  test('an account without recovery codes stays on the form', async () => {
    passwordLogin.mockResolvedValueOnce(passkeyStep(false))
    startAuthentication.mockRejectedValueOnce(dismissed)
    await openPage()
    await click('Login')
    expect(findButton('Login')).toBeDefined()
    expect(findButton('Recovery')).toBeUndefined()
  })
})
