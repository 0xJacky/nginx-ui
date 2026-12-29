import type { Diagram } from '../types'
import { terms } from '../terms'

const browser = { icon: 'browser', title: terms.browser } as const
const ui = { icon: 'ui', title: 'Nginx UI' } as const
const nginx = { icon: 'nginx', title: 'Nginx' } as const
const lead = ['Host A, lead node', '主机 A，主节点', '主機 A，主節點'] as [string, string, string]
const peerB = ['Host B, peer', '主机 B，对等节点', '主機 B，對等節點'] as [string, string, string]
const peerC = ['Host C, peer', '主机 C，对等节点', '主機 C，對等節點'] as [string, string, string]

export default {
  caption: ['You work on the lead node, and it forwards your actions to the peers', '在主节点上操作，由它转发到各对等节点', '在主節點上操作，由它轉送到各對等節點'],
  description: [
    'The browser opens Nginx UI on the lead node, host A. This Nginx UI forwards requests to the Nginx UI on hosts B and C. Every Nginx UI manages the Nginx on its own host.',
    '浏览器打开主机 A（主节点）上的 Nginx UI，它把请求转发到主机 B 和主机 C 上的 Nginx UI。每个 Nginx UI 管理本机的 Nginx。',
    '瀏覽器開啟主機 A（主節點）上的 Nginx UI，它把請求轉送到主機 B 和主機 C 上的 Nginx UI。每個 Nginx UI 管理本機的 Nginx。',
  ],
  wide: {
    width: 640,
    height: 288,
    groups: [
      { x: 164, y: 0, width: 312, height: 112, title: lead },
      { x: 0, y: 176, width: 312, height: 112, title: peerB, titleAtEnd: true },
      { x: 328, y: 176, width: 312, height: 112, title: peerC, titleAtEnd: true },
    ],
    nodes: {
      browser: { ...browser, x: 0, y: 40, width: 128 },
      a: { ...ui, x: 180, y: 40, width: 132 },
      an: { ...nginx, x: 344, y: 40, width: 116 },
      b: { ...ui, x: 16, y: 216, width: 132 },
      bn: { ...nginx, x: 180, y: 216, width: 116 },
      c: { ...ui, x: 344, y: 216, width: 132 },
      cn: { ...nginx, x: 508, y: 216, width: 116 },
    },
    edges: [
      { from: 'browser.right', to: 'a.left' },
      { from: 'a.right', to: 'an.left', kind: 'control' },
      { from: 'b.right', to: 'bn.left', kind: 'control' },
      { from: 'c.right', to: 'cn.left', kind: 'control' },
      { from: 'a.bottom', to: 'b.top', kind: 'control', turn: 144 },
      { from: 'a.bottom', to: 'c.top', kind: 'control', turn: 144 },
    ],
  },
  narrow: {
    width: 328,
    height: 456,
    groups: [
      { x: 0, y: 88, width: 328, height: 112, title: lead, titleAtEnd: true },
      { x: 44, y: 216, width: 284, height: 112, title: peerB, titleAtEnd: true },
      { x: 44, y: 344, width: 284, height: 112, title: peerC, titleAtEnd: true },
    ],
    nodes: {
      browser: { ...browser, x: 16, y: 0, width: 132 },
      a: { ...ui, x: 16, y: 128, width: 132 },
      an: { ...nginx, x: 196, y: 128, width: 116 },
      b: { ...ui, x: 60, y: 256, width: 124 },
      bn: { ...nginx, x: 208, y: 256, width: 108 },
      c: { ...ui, x: 60, y: 384, width: 124 },
      cn: { ...nginx, x: 208, y: 384, width: 108 },
    },
    edges: [
      { from: 'browser.bottom', to: 'a.top' },
      { from: 'a.right', to: 'an.left', kind: 'control' },
      { from: 'b.right', to: 'bn.left', kind: 'control' },
      { from: 'c.right', to: 'cn.left', kind: 'control' },
      { from: 'a.bottom', to: 'b.left', kind: 'control', rail: 28 },
      { from: 'a.bottom', to: 'c.left', kind: 'control', rail: 28 },
    ],
  },
} satisfies Diagram as Diagram
