import type { Diagram } from '../types'
import { terms } from '../terms'

const clients = { icon: 'users', title: terms.clients } as const
const nginx = { icon: 'nginx', title: 'Nginx', detail: ['TCP port 5432', 'TCP 5432 端口', 'TCP 5432 連接埠'] } as const
const main = { icon: 'database', title: '192.0.2.10', detail: ['Port 5432', '5432 端口', '5432 連接埠'] } as const
const backup = { icon: 'database', title: '192.0.2.11', detail: ['Backup', '备用', '備用'] } as const
const upstream = 'upstream postgres'

export default {
  caption: ['The backup server is used only when the first one is not available', '只有第一台服务器不可用时才会使用备用服务器', '只有第一台伺服器無法使用時才會使用備用伺服器'],
  description: [
    'Clients connect to Nginx on TCP port 5432. Nginx passes the connections to 192.0.2.10 port 5432. The server 192.0.2.11 is a backup that is used only when the first one is not available.',
    '客户端连接 Nginx 的 TCP 5432 端口，Nginx 把连接转发到 192.0.2.10 的 5432 端口。192.0.2.11 是备用服务器，只在前者不可用时使用。',
    '用戶端連線到 Nginx 的 TCP 5432 連接埠，Nginx 把連線轉送到 192.0.2.10 的 5432 連接埠。192.0.2.11 是備用伺服器，只在前者無法使用時使用。',
  ],
  wide: {
    width: 640,
    height: 184,
    groups: [{ x: 440, y: 0, width: 200, height: 184, title: upstream }],
    nodes: {
      clients: { ...clients, x: 0, y: 76, width: 144 },
      nginx: { ...nginx, x: 208, y: 76, width: 176 },
      main: { ...main, x: 456, y: 40, width: 168 },
      backup: { ...backup, x: 456, y: 112, width: 168 },
    },
    edges: [
      { from: 'clients.right', to: 'nginx.left' },
      { from: 'nginx.right', to: 'main.left', turn: 412 },
      { from: 'nginx.right', to: 'backup.left', turn: 412, dashed: true },
    ],
  },
  narrow: {
    width: 280,
    height: 352,
    groups: [{ x: 40, y: 168, width: 240, height: 184, title: upstream }],
    nodes: {
      clients: { ...clients, x: 0, y: 0, width: 208 },
      nginx: { ...nginx, x: 0, y: 84, width: 208 },
      main: { ...main, x: 56, y: 208, width: 208 },
      backup: { ...backup, x: 56, y: 280, width: 208 },
    },
    edges: [
      { from: 'clients.bottom', to: 'nginx.top' },
      { from: 'nginx.bottom', to: 'main.left', rail: 24 },
      { from: 'nginx.bottom', to: 'backup.left', rail: 24, dashed: true },
    ],
  },
} satisfies Diagram as Diagram
