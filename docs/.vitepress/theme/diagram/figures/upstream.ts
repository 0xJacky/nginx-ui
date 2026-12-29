import type { Diagram } from '../types'

const shop = { icon: 'app', title: 'shop.example.com' } as const
const api = { icon: 'app', title: 'api.example.com' } as const
const group = { icon: 'split', title: 'backend', detail: ['Upstream group', 'Upstream 分组', 'Upstream 群組'] } as const
const port = ['Port 8080', '8080 端口', '8080 連接埠'] as [string, string, string]
const first = { icon: 'nodes', title: '192.0.2.21', detail: port } as const
const second = { icon: 'nodes', title: '192.0.2.22', detail: port } as const
const third = { icon: 'nodes', title: '192.0.2.23', detail: port } as const

export default {
  caption: ['Several sites share one group, and a change to the group applies to all of them', '多个站点共用一个分组，修改分组后对所有站点生效', '多個網站共用一個群組，修改群組後對所有網站生效'],
  description: [
    'Two sites, shop.example.com and api.example.com, proxy to the upstream group backend. The group spreads the requests across three servers.',
    'shop.example.com 和 api.example.com 两个站点都代理到 Upstream 分组 backend，分组把请求分配到三台服务器。',
    'shop.example.com 和 api.example.com 兩個網站都代理到 Upstream 群組 backend，群組把請求分配到三台伺服器。',
  ],
  wide: {
    width: 640,
    height: 200,
    nodes: {
      shop: { ...shop, x: 0, y: 36, width: 196 },
      api: { ...api, x: 0, y: 108, width: 196 },
      group: { ...group, x: 252, y: 72, width: 164 },
      first: { ...first, x: 472, y: 0, width: 168 },
      second: { ...second, x: 472, y: 72, width: 168 },
      third: { ...third, x: 472, y: 144, width: 168 },
    },
    edges: [
      { from: 'shop.right', to: 'group.left', turn: 224 },
      { from: 'api.right', to: 'group.left', turn: 224 },
      { from: 'group.right', to: 'first.left', turn: 444 },
      { from: 'group.right', to: 'second.left' },
      { from: 'group.right', to: 'third.left', turn: 444 },
    ],
  },
  narrow: {
    width: 280,
    height: 428,
    nodes: {
      shop: { ...shop, x: 0, y: 0, width: 232 },
      api: { ...api, x: 0, y: 68, width: 232 },
      group: { ...group, x: 0, y: 152, width: 232 },
      first: { ...first, x: 48, y: 236, width: 232 },
      second: { ...second, x: 48, y: 304, width: 232 },
      third: { ...third, x: 48, y: 372, width: 232 },
    },
    edges: [
      { from: 'shop.right', to: 'group.right', turn: 262 },
      { from: 'api.right', to: 'group.right', turn: 262 },
      { from: 'group.bottom', to: 'first.left', rail: 24 },
      { from: 'group.bottom', to: 'second.left', rail: 24 },
      { from: 'group.bottom', to: 'third.left', rail: 24 },
    ],
  },
} satisfies Diagram as Diagram
