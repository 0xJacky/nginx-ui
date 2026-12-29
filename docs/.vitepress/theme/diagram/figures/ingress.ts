import type { Diagram } from '../types'
import { terms } from '../terms'

const controller = { icon: 'controller', title: ['Controller', '控制器', '控制器'] } as const
const clients = { icon: 'users', title: terms.clients } as const
const ui = { icon: 'ui', title: 'Nginx UI', detail: 'API' } as const
const nginx = { icon: 'nginx', title: 'Nginx', detail: ['Port 443', '443 端口', '443 連接埠'] } as const
const tunnel = { icon: 'tunnel', title: ['Tunnel port', '隧道端口', '通道連接埠'], detail: '127.0.0.1' } as const
const service = { icon: 'app', title: ['Service', '服务', '服務'] } as const
const host = ['Host', '主机', '主機'] as [string, string, string]

export default {
  caption: ['The controller declares an ingress, and Nginx UI sets up Nginx for it', '控制器声明 ingress，Nginx UI 据此配置 Nginx', '控制器宣告 ingress，Nginx UI 據此設定 Nginx'],
  description: [
    'A controller declares ingresses through the API of Nginx UI, which writes the Nginx configuration and the certificate. Clients reach Nginx over HTTPS on port 443. Nginx passes the requests to a tunnel port on 127.0.0.1, which leads to the service.',
    '控制器通过 Nginx UI 的 API 声明 ingress，Nginx UI 写入 Nginx 配置和证书。客户端通过 HTTPS 访问 Nginx 的 443 端口，Nginx 把请求转发到 127.0.0.1 上的隧道端口，再到达服务。',
    '控制器透過 Nginx UI 的 API 宣告 ingress，Nginx UI 寫入 Nginx 設定和憑證。用戶端透過 HTTPS 存取 Nginx 的 443 連接埠，Nginx 把請求轉送到 127.0.0.1 上的通道連接埠，再到達服務。',
  ],
  wide: {
    width: 640,
    height: 288,
    groups: [{ x: 200, y: 0, width: 440, height: 200, title: host }],
    nodes: {
      controller: { ...controller, x: 0, y: 40, width: 144 },
      clients: { ...clients, x: 0, y: 128, width: 144 },
      ui: { ...ui, x: 216, y: 40, width: 176 },
      nginx: { ...nginx, x: 216, y: 128, width: 176 },
      tunnel: { ...tunnel, x: 448, y: 128, width: 176 },
      service: { ...service, x: 448, y: 232, width: 176 },
    },
    edges: [
      { from: 'controller.right', to: 'ui.left', kind: 'control' },
      { from: 'ui.bottom', to: 'nginx.top', kind: 'control' },
      { from: 'clients.right', to: 'nginx.left' },
      { from: 'nginx.right', to: 'tunnel.left' },
      { from: 'tunnel.bottom', to: 'service.top' },
    ],
  },
  narrow: {
    width: 280,
    height: 456,
    groups: [{ x: 0, y: 88, width: 280, height: 280, title: host, titleAtEnd: true }],
    nodes: {
      controller: { ...controller, x: 0, y: 0, width: 144 },
      clients: { ...clients, x: 160, y: 0, width: 120 },
      ui: { ...ui, x: 16, y: 128, width: 176 },
      nginx: { ...nginx, x: 16, y: 212, width: 176 },
      tunnel: { ...tunnel, x: 16, y: 296, width: 176 },
      service: { ...service, x: 16, y: 400, width: 176 },
    },
    edges: [
      { from: 'controller.bottom', to: 'ui.top', kind: 'control', shift: [0, -32] },
      { from: 'ui.bottom', to: 'nginx.top', kind: 'control' },
      { from: 'clients.bottom', to: 'nginx.right' },
      { from: 'nginx.bottom', to: 'tunnel.top' },
      { from: 'tunnel.bottom', to: 'service.top' },
    ],
  },
} satisfies Diagram as Diagram
