import type { Diagram } from '../types'
import { terms } from '../terms'

const browser = { icon: 'browser', title: terms.browser } as const
const nginx = { icon: 'nginx', title: 'Nginx', detail: ['Ports 80, 443', '80、443 端口', '80、443 連接埠'] } as const
const ui = { icon: 'ui', title: 'Nginx UI', detail: ['Port 9000', '9000 端口', '9000 連接埠'] } as const
const sites = { icon: 'app', title: terms.yourSites } as const
const container = ['Container', '容器', '容器'] as [string, string, string]
const ports = ['8080, 8443', '8080、8443', '8080、8443'] as [string, string, string]

export default {
  caption: ['Nginx in the container serves your sites and Nginx UI', '容器中的 Nginx 同时提供您的站点和 Nginx UI', '容器中的 Nginx 同時提供您的網站和 Nginx UI'],
  description: [
    'The browser uses the host ports 8080 and 8443, which lead to Nginx on ports 80 and 443 in the container. Nginx passes requests to Nginx UI on port 9000 and also serves your own sites.',
    '浏览器访问宿主机的 8080 和 8443 端口，它们映射到容器中 Nginx 的 80 和 443 端口。Nginx 把请求转发到 9000 端口的 Nginx UI，同时也提供您自己的站点。',
    '瀏覽器存取宿主機的 8080 和 8443 連接埠，它們對應到容器中 Nginx 的 80 和 443 連接埠。Nginx 把請求轉送到 9000 連接埠的 Nginx UI，同時也提供您自己的網站。',
  ],
  wide: {
    width: 640,
    height: 184,
    groups: [{ x: 216, y: 0, width: 424, height: 184, title: container }],
    nodes: {
      browser: { ...browser, x: 0, y: 76, width: 136 },
      nginx: { ...nginx, x: 232, y: 76, width: 172 },
      ui: { ...ui, x: 460, y: 40, width: 164 },
      sites: { ...sites, x: 460, y: 112, width: 164 },
    },
    edges: [
      { from: 'browser.right', to: 'nginx.left', label: ports, labelAt: [176, 90] },
      { from: 'nginx.right', to: 'ui.left' },
      { from: 'nginx.right', to: 'sites.left' },
    ],
  },
  narrow: {
    width: 280,
    height: 368,
    groups: [{ x: 0, y: 104, width: 280, height: 264, title: container, titleAtEnd: true }],
    nodes: {
      browser: { ...browser, x: 16, y: 0, width: 200 },
      nginx: { ...nginx, x: 16, y: 144, width: 200 },
      ui: { ...ui, x: 56, y: 224, width: 208 },
      sites: { ...sites, x: 56, y: 296, width: 208 },
    },
    edges: [
      { from: 'browser.bottom', to: 'nginx.top', label: ports, labelAt: [160, 78] },
      { from: 'nginx.bottom', to: 'ui.left', rail: 34 },
      { from: 'nginx.bottom', to: 'sites.left', rail: 34 },
    ],
  },
} satisfies Diagram as Diagram
