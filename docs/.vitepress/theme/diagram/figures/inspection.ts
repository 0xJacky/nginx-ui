import type { Diagram } from '../types'
import { terms } from '../terms'

const clients = { icon: 'users', title: terms.clients } as const
const nginx = { icon: 'nginx', title: 'Nginx' } as const
const app = { icon: 'app', title: ['Your application', '您的应用', '您的應用程式'] } as const
const ui = { icon: 'ui', title: 'Nginx UI', detail: ['UDP port 51400', 'UDP 51400 端口', 'UDP 51400 連接埠'] } as const
const store = { icon: 'database', title: 'inspect.db' } as const
const reports = ['reports requests', '报告请求', '回報請求'] as [string, string, string]
const blocklist = ['blocklist', '封锁列表', '封鎖清單'] as [string, string, string]

export default {
  caption: ['Nginx reports every request to Nginx UI, without a log file', 'Nginx 直接向 Nginx UI 报告每个请求，不经过日志文件', 'Nginx 直接向 Nginx UI 回報每個請求，不經過日誌檔案'],
  description: [
    'Clients send requests to Nginx, which passes them to your application. Nginx also reports every request to Nginx UI over UDP on 127.0.0.1 port 51400. Nginx UI stores them in inspect.db and gives Nginx the list of blocked clients.',
    '客户端把请求发给 Nginx，Nginx 再转发到您的应用。Nginx 同时通过 UDP 127.0.0.1:51400 把每个请求报告给 Nginx UI。Nginx UI 把它们存入 inspect.db，并向 Nginx 提供封锁列表。',
    '用戶端把請求傳給 Nginx，Nginx 再轉送到您的應用程式。Nginx 同時透過 UDP 127.0.0.1:51400 把每個請求回報給 Nginx UI。Nginx UI 把它們存入 inspect.db，並向 Nginx 提供封鎖清單。',
  ],
  wide: {
    width: 640,
    height: 192,
    nodes: {
      clients: { ...clients, x: 0, y: 0, width: 144 },
      nginx: { ...nginx, x: 216, y: 0, width: 184 },
      app: { ...app, x: 456, y: 0, width: 184 },
      ui: { ...ui, x: 216, y: 136, width: 184 },
      store: { ...store, x: 456, y: 136, width: 184 },
    },
    edges: [
      { from: 'clients.right', to: 'nginx.left' },
      { from: 'nginx.right', to: 'app.left' },
      { from: 'nginx.bottom', to: 'ui.top', shift: [-48, -48], label: reports, labelAt: [198, 96] },
      { from: 'ui.top', to: 'nginx.bottom', kind: 'control', shift: [48, 48], label: blocklist, labelAt: [398, 96] },
      { from: 'ui.right', to: 'store.left', kind: 'control' },
    ],
  },
  narrow: {
    width: 280,
    height: 384,
    nodes: {
      clients: { ...clients, x: 0, y: 0, width: 200 },
      nginx: { ...nginx, x: 0, y: 84, width: 200 },
      app: { ...app, x: 48, y: 168, width: 200 },
      ui: { ...ui, x: 48, y: 240, width: 200 },
      store: { ...store, x: 48, y: 328, width: 200 },
    },
    edges: [
      { from: 'clients.bottom', to: 'nginx.top' },
      { from: 'nginx.bottom', to: 'app.left', rail: 24 },
      { from: 'nginx.bottom', to: 'ui.left', rail: 24 },
      { from: 'ui.right', to: 'nginx.right', kind: 'control', turn: 268 },
      { from: 'ui.bottom', to: 'store.top', kind: 'control' },
    ],
  },
} satisfies Diagram as Diagram
