import type { Diagram } from '../types'

const authority = { icon: 'certificate', title: ['Certificate authority', '证书颁发机构', '憑證授權單位'], detail: ['such as Let\'s Encrypt', '例如 Let\'s Encrypt', '例如 Let\'s Encrypt'] } as const
const ui = { icon: 'ui', title: 'Nginx UI', detail: ['issues, renews', '签发与续期', '簽發與續期'] } as const
const nginx = { icon: 'nginx', title: ['Local Nginx', '本机 Nginx', '本機 Nginx'], detail: ['writes files, reloads', '写入文件并重载', '寫入檔案並重新載入'] } as const
const nodes = { icon: 'nodes', title: ['Other nodes', '其他节点', '其他節點'], detail: ['syncs', '同步', '同步'] } as const
const target = { icon: 'cloud', title: ['Deploy target', '部署目标', '部署目標'], detail: ['CDN, using a plugin', '通过插件推送到 CDN', '透過外掛推送到 CDN'] } as const

export default {
  caption: ['One certificate, up to three places', '一张证书，最多送往三处', '一張憑證，最多送往三處'],
  description: [
    'Nginx UI gets a certificate from a certificate authority over ACME and renews it. It writes the files for Nginx on this server and reloads it, syncs them to other nodes, and pushes them to a deploy target such as a CDN through a plugin.',
    'Nginx UI 通过 ACME 从证书颁发机构获取证书并续期。它为本机 Nginx 写入文件并重载，把证书同步到其他节点，并通过插件推送到 CDN 等部署目标。',
    'Nginx UI 透過 ACME 從憑證授權單位取得憑證並續期。它為本機 Nginx 寫入檔案並重新載入，把憑證同步到其他節點，並透過外掛推送到 CDN 等部署目標。',
  ],
  wide: {
    width: 640,
    height: 200,
    nodes: {
      authority: { ...authority, x: 0, y: 72, width: 208 },
      ui: { ...ui, x: 262, y: 72, width: 152 },
      nginx: { ...nginx, x: 448, y: 0, width: 192 },
      nodes: { ...nodes, x: 448, y: 72, width: 192 },
      target: { ...target, x: 448, y: 144, width: 192 },
    },
    edges: [
      { from: 'authority.right', to: 'ui.left', both: true, label: 'ACME', labelAt: [235, 86] },
      { from: 'ui.right', to: 'nginx.left', kind: 'control', turn: 430 },
      { from: 'ui.right', to: 'nodes.left', kind: 'control' },
      { from: 'ui.right', to: 'target.left', kind: 'control', turn: 430 },
    ],
  },
  narrow: {
    width: 280,
    height: 368,
    nodes: {
      authority: { ...authority, x: 0, y: 0, width: 216 },
      ui: { ...ui, x: 0, y: 96, width: 216 },
      nginx: { ...nginx, x: 48, y: 176, width: 232 },
      nodes: { ...nodes, x: 48, y: 244, width: 232 },
      target: { ...target, x: 48, y: 312, width: 232 },
    },
    edges: [
      { from: 'authority.bottom', to: 'ui.top', both: true, label: 'ACME', labelAt: [138, 76] },
      { from: 'ui.bottom', to: 'nginx.left', kind: 'control', rail: 24 },
      { from: 'ui.bottom', to: 'nodes.left', kind: 'control', rail: 24 },
      { from: 'ui.bottom', to: 'target.left', kind: 'control', rail: 24 },
    ],
  },
} satisfies Diagram as Diagram
