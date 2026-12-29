import type { Diagram } from '../types'

const ingress = { icon: 'browser', title: 'Ingress', detail: ['optional', '可选', '可選'] } as const
const service = { icon: 'split', title: 'Service', detail: ['Port 80', '80 端口', '80 連接埠'] } as const
const nginx = { icon: 'nginx', title: 'Nginx', detail: ['Port 80', '80 端口', '80 連接埠'] } as const
const ui = { icon: 'ui', title: 'Nginx UI', detail: ['Port 9000', '9000 端口', '9000 連接埠'] } as const
const nginxVolume = { icon: 'database', title: ['Volume', '持久卷', '持久磁碟區'], detail: '/etc/nginx' } as const
const uiVolume = { ...nginxVolume, detail: '/etc/nginx-ui' } as const

export default {
  caption: ['The chart runs Nginx and Nginx UI in one pod, with a volume for each', 'Chart 在一个 Pod 中运行 Nginx 和 Nginx UI，各有一个持久卷', 'Chart 在一個 Pod 中執行 Nginx 和 Nginx UI，各有一個持久磁碟區'],
  description: [
    'Requests reach the Service on port 80, with an optional Ingress in front of it. The Service leads to one pod, in which Nginx on port 80 passes requests to Nginx UI on port 9000. Two persistent volumes hold /etc/nginx and /etc/nginx-ui.',
    '请求到达 80 端口的 Service，前面可以加一个 Ingress。Service 指向唯一的 Pod，其中 80 端口的 Nginx 把请求转发到 9000 端口的 Nginx UI。两个持久卷分别保存 /etc/nginx 和 /etc/nginx-ui。',
    '請求到達 80 連接埠的 Service，前面可以加一個 Ingress。Service 指向唯一的 Pod，其中 80 連接埠的 Nginx 把請求轉送到 9000 連接埠的 Nginx UI。兩個持久磁碟區分別儲存 /etc/nginx 和 /etc/nginx-ui。',
  ],
  wide: {
    width: 640,
    height: 200,
    groups: [{ x: 208, y: 0, width: 208, height: 200, title: 'Pod' }],
    nodes: {
      ingress: { ...ingress, x: 0, y: 128, width: 152 },
      service: { ...service, x: 0, y: 40, width: 152 },
      nginx: { ...nginx, x: 224, y: 40, width: 176 },
      ui: { ...ui, x: 224, y: 128, width: 176 },
      nginxVolume: { ...nginxVolume, x: 472, y: 40, width: 168 },
      uiVolume: { ...uiVolume, x: 472, y: 128, width: 168 },
    },
    edges: [
      { from: 'ingress.top', to: 'service.bottom', dashed: true },
      { from: 'service.right', to: 'nginx.left' },
      { from: 'nginx.bottom', to: 'ui.top' },
      { from: 'nginx.right', to: 'nginxVolume.left' },
      { from: 'ui.right', to: 'uiVolume.left', kind: 'control' },
    ],
  },
  narrow: {
    width: 272,
    height: 520,
    groups: [{ x: 0, y: 168, width: 272, height: 200, title: 'Pod' }],
    nodes: {
      ingress: { ...ingress, x: 16, y: 0, width: 208 },
      service: { ...service, x: 16, y: 84, width: 208 },
      nginx: { ...nginx, x: 16, y: 208, width: 208 },
      ui: { ...ui, x: 16, y: 296, width: 208 },
      uiVolume: { ...uiVolume, x: 16, y: 396, width: 208 },
      nginxVolume: { ...nginxVolume, x: 16, y: 464, width: 208 },
    },
    edges: [
      { from: 'ingress.bottom', to: 'service.top', dashed: true },
      { from: 'service.bottom', to: 'nginx.top' },
      { from: 'nginx.bottom', to: 'ui.top' },
      { from: 'nginx.right', to: 'nginxVolume.right', turn: 250 },
      { from: 'ui.bottom', to: 'uiVolume.top', kind: 'control' },
    ],
  },
} satisfies Diagram as Diagram
