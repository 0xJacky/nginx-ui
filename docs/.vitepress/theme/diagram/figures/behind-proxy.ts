import type { Diagram } from '../types'

const visitor = ['Visitor', '访客', '訪客'] as [string, string, string]
const first = { icon: 'users', title: visitor, detail: '203.0.113.7' } as const
const second = { icon: 'users', title: visitor, detail: '203.0.113.8' } as const
const proxy = { icon: 'cloud', title: ['Proxy or CDN', '代理或 CDN', '代理或 CDN'], detail: '192.0.2.80' } as const
const nginx = { icon: 'nginx', title: 'Nginx', detail: ['sees 192.0.2.80', '看到 192.0.2.80', '看到 192.0.2.80'] } as const

export default {
  caption: ['Without further configuration, every visitor has the address of the proxy', '如果没有额外配置，所有访客的地址都是代理的地址', '如果沒有額外設定，所有訪客的位址都是代理的位址'],
  description: [
    'Two visitors, 203.0.113.7 and 203.0.113.8, reach Nginx through a proxy or CDN. Without further configuration, Nginx sees 192.0.2.80, the address of the proxy, for both.',
    '两位访客 203.0.113.7 和 203.0.113.8 经过代理或 CDN 访问 Nginx。如果没有额外配置，Nginx 看到的都是代理的地址 192.0.2.80。',
    '兩位訪客 203.0.113.7 和 203.0.113.8 經過代理或 CDN 存取 Nginx。如果沒有額外設定，Nginx 看到的都是代理的位址 192.0.2.80。',
  ],
  wide: {
    width: 640,
    height: 128,
    nodes: {
      first: { ...first, x: 0, y: 0, width: 168 },
      second: { ...second, x: 0, y: 72, width: 168 },
      proxy: { ...proxy, x: 232, y: 36, width: 176 },
      nginx: { ...nginx, x: 464, y: 36, width: 176 },
    },
    edges: [
      { from: 'first.right', to: 'proxy.left', turn: 200 },
      { from: 'second.right', to: 'proxy.left', turn: 200 },
      { from: 'proxy.right', to: 'nginx.left' },
    ],
  },
  narrow: {
    width: 264,
    height: 292,
    nodes: {
      first: { ...first, x: 0, y: 0, width: 216 },
      second: { ...second, x: 0, y: 68, width: 216 },
      proxy: { ...proxy, x: 0, y: 152, width: 216 },
      nginx: { ...nginx, x: 0, y: 236, width: 216 },
    },
    edges: [
      { from: 'first.right', to: 'proxy.right', turn: 246 },
      { from: 'second.right', to: 'proxy.right', turn: 246 },
      { from: 'proxy.bottom', to: 'nginx.top' },
    ],
  },
} satisfies Diagram as Diagram
