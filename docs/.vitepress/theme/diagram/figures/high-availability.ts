import type { Diagram } from '../types'
import { terms } from '../terms'

const clients = { icon: 'users', title: terms.clients } as const
const vip = { icon: 'address', title: ['Virtual IP', '虚拟 IP', '虛擬 IP'], detail: '192.0.2.100' } as const
const nginx = { icon: 'nginx', title: 'Nginx', detail: ['with Keepalived', '与 Keepalived', '與 Keepalived'] } as const
const ui = { icon: 'ui', title: 'Nginx UI' } as const
const first = ['Server 1, 192.0.2.11', '服务器 1，192.0.2.11', '伺服器 1，192.0.2.11'] as [string, string, string]
const second = ['Server 2, 192.0.2.12', '服务器 2，192.0.2.12', '伺服器 2，192.0.2.12'] as [string, string, string]

export default {
  caption: ['Keepalived moves the address after a failure, Nginx UI keeps the configuration the same', '故障后由 Keepalived 切换地址，Nginx UI 让两边的配置保持一致', '故障後由 Keepalived 切換位址，Nginx UI 讓兩邊的設定保持一致'],
  description: [
    'Clients use the virtual address 192.0.2.100. It leads to server 1, and to server 2 after a failure. Keepalived on both servers talks over VRRP. Nginx UI on server 1 sends the configuration to server 2.',
    '客户端使用虚拟地址 192.0.2.100。它平时指向服务器 1，故障后指向服务器 2。两台服务器上的 Keepalived 通过 VRRP 通信。服务器 1 上的 Nginx UI 把配置发送到服务器 2。',
    '用戶端使用虛擬位址 192.0.2.100。它平時指向伺服器 1，故障後指向伺服器 2。兩台伺服器上的 Keepalived 透過 VRRP 通訊。伺服器 1 上的 Nginx UI 把設定傳送到伺服器 2。',
  ],
  wide: {
    width: 640,
    height: 296,
    groups: [
      { x: 0, y: 112, width: 288, height: 184, title: first },
      { x: 352, y: 112, width: 288, height: 184, title: second },
    ],
    nodes: {
      clients: { ...clients, x: 0, y: 0, width: 144 },
      vip: { ...vip, x: 232, y: 0, width: 176 },
      nginx1: { ...nginx, x: 16, y: 152, width: 256 },
      ui1: { ...ui, x: 16, y: 224, width: 256 },
      nginx2: { ...nginx, x: 368, y: 152, width: 256 },
      ui2: { ...ui, x: 368, y: 224, width: 256 },
    },
    edges: [
      { from: 'clients.right', to: 'vip.left' },
      { from: 'vip.bottom', to: 'nginx1.top', turn: 84, shift: [0, 60] },
      { from: 'vip.bottom', to: 'nginx2.top', turn: 84, shift: [0, 60], dashed: true },
      { from: 'nginx1.right', to: 'nginx2.left', both: true, label: 'VRRP', labelAt: [320, 168] },
      { from: 'ui1.right', to: 'ui2.left', kind: 'control' },
    ],
  },
  narrow: {
    width: 280,
    height: 552,
    groups: [
      { x: 0, y: 160, width: 280, height: 184, title: first },
      { x: 0, y: 368, width: 280, height: 184, title: second },
    ],
    nodes: {
      clients: { ...clients, x: 24, y: 0, width: 224 },
      vip: { ...vip, x: 24, y: 80, width: 224 },
      nginx1: { ...nginx, x: 24, y: 200, width: 224 },
      ui1: { ...ui, x: 24, y: 272, width: 224 },
      nginx2: { ...nginx, x: 24, y: 408, width: 224 },
      ui2: { ...ui, x: 24, y: 480, width: 224 },
    },
    edges: [
      { from: 'clients.bottom', to: 'vip.top' },
      { from: 'vip.bottom', to: 'nginx1.top', shift: [60, 60] },
      { from: 'vip.right', to: 'nginx2.right', turn: 266, dashed: true },
      { from: 'ui1.left', to: 'ui2.left', turn: 10, kind: 'control' },
    ],
  },
} satisfies Diagram as Diagram
