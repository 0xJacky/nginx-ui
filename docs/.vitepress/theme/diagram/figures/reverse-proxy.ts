import type { Diagram } from '../types'
import { terms } from '../terms'

const browser = { width: 152, icon: 'browser', title: terms.browser } as const
const nginx = { width: 176, icon: 'nginx', title: 'Nginx', detail: ['Port 443', '443 端口', '443 連接埠'] } as const
const ui = { width: 176, icon: 'ui', title: 'Nginx UI', detail: '127.0.0.1:9000' } as const
const server = ['Server', '服务器', '伺服器'] as [string, string, string]

export default {
  caption: ['Nginx receives the requests and passes them to Nginx UI', 'Nginx 接收请求，再转发给 Nginx UI', 'Nginx 接收請求，再轉送給 Nginx UI'],
  description: [
    'The browser reaches Nginx over HTTPS on port 443. Nginx passes the requests over HTTP to Nginx UI at 127.0.0.1 port 9000 on the same server.',
    '浏览器通过 HTTPS 访问 Nginx 的 443 端口，Nginx 通过 HTTP 把请求转发到同一台服务器上 127.0.0.1:9000 的 Nginx UI。',
    '瀏覽器透過 HTTPS 存取 Nginx 的 443 連接埠，Nginx 透過 HTTP 把請求轉送到同一台伺服器上 127.0.0.1:9000 的 Nginx UI。',
  ],
  wide: {
    width: 640,
    height: 112,
    groups: [{ x: 208, y: 0, width: 432, height: 112, title: server }],
    nodes: {
      browser: { ...browser, x: 0, y: 40 },
      nginx: { ...nginx, x: 224, y: 40 },
      ui: { ...ui, x: 448, y: 40 },
    },
    edges: [
      { from: 'browser.right', to: 'nginx.left', label: 'HTTPS', labelAt: [180, 54] },
      { from: 'nginx.right', to: 'ui.left' },
    ],
  },
  narrow: {
    width: 264,
    height: 312,
    groups: [{ x: 0, y: 112, width: 264, height: 200, title: server }],
    nodes: {
      browser: { ...browser, x: 44, y: 0, width: 176 },
      nginx: { ...nginx, x: 44, y: 148 },
      ui: { ...ui, x: 44, y: 240 },
    },
    edges: [
      { from: 'browser.bottom', to: 'nginx.top', label: 'HTTPS', labelAt: [162, 78] },
      { from: 'nginx.bottom', to: 'ui.top' },
    ],
  },
} satisfies Diagram as Diagram
