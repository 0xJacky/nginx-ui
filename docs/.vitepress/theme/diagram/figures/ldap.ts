import type { Diagram } from '../types'
import { terms } from '../terms'

const browser = { icon: 'browser', title: terms.browser } as const
const ui = { icon: 'ui', title: 'Nginx UI', detail: ['user, role', '用户、角色', '使用者、角色'] } as const
const provider = { icon: 'key', title: ['Identity provider', '身份提供商', '身分提供者'], detail: ['login, MFA', '登录、MFA', '登入、MFA'] } as const
const directory = { icon: 'directory', title: ['Directory', '目录', '目錄'], detail: ['LDAP, Active Directory', 'LDAP、Active Directory', 'LDAP、Active Directory'] } as const

export default {
  caption: ['Only the identity provider talks to the directory', '只有身份提供商会访问目录', '只有身分提供者會存取目錄'],
  description: [
    'The browser opens Nginx UI and signs in at the identity provider. Nginx UI and the provider use OpenID Connect. Only the provider talks to LDAP or Active Directory, over LDAPS.',
    '浏览器打开 Nginx UI，并在身份提供商处登录。Nginx UI 与身份提供商使用 OpenID Connect。只有身份提供商通过 LDAPS 访问 LDAP 或 Active Directory。',
    '瀏覽器開啟 Nginx UI，並在身分提供者處登入。Nginx UI 與身分提供者使用 OpenID Connect。只有身分提供者透過 LDAPS 存取 LDAP 或 Active Directory。',
  ],
  wide: {
    width: 640,
    height: 176,
    nodes: {
      browser: { ...browser, x: 0, y: 60, width: 136 },
      ui: { ...ui, x: 192, y: 0, width: 188 },
      provider: { ...provider, x: 192, y: 120, width: 188 },
      directory: { ...directory, x: 440, y: 120, width: 200 },
    },
    edges: [
      { from: 'browser.right', to: 'ui.left', turn: 164 },
      { from: 'browser.right', to: 'provider.left', turn: 164 },
      { from: 'ui.bottom', to: 'provider.top', kind: 'control', both: true, label: 'OpenID Connect', labelAt: [346, 88] },
      { from: 'provider.right', to: 'directory.left', label: 'LDAPS', labelAt: [410, 134] },
    ],
  },
  narrow: {
    width: 280,
    height: 340,
    nodes: {
      browser: { ...browser, x: 0, y: 0, width: 216 },
      ui: { ...ui, x: 0, y: 84, width: 216 },
      provider: { ...provider, x: 0, y: 184, width: 216 },
      directory: { ...directory, x: 0, y: 284, width: 216 },
    },
    edges: [
      { from: 'browser.bottom', to: 'ui.top' },
      { from: 'browser.right', to: 'provider.right', turn: 252 },
      { from: 'ui.bottom', to: 'provider.top', kind: 'control', both: true, label: 'OpenID Connect', labelAt: [166, 162] },
      { from: 'provider.bottom', to: 'directory.top', label: 'LDAPS', labelAt: [138, 262] },
    ],
  },
} satisfies Diagram as Diagram
