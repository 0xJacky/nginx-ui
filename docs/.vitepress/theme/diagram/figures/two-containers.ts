import type { Diagram } from '../types'

const ui = { icon: 'ui', title: 'Nginx UI' } as const
const docker = { icon: 'container', title: 'Docker', detail: 'docker.sock' } as const
const nginx = { icon: 'nginx', title: 'Nginx' } as const
const files = { icon: 'files', title: ['Shared mounts', '共享挂载', '共用掛載'], detail: ['configuration, logs', '配置、日志', '設定、日誌'] } as const
const first = ['Nginx UI container', 'Nginx UI 容器', 'Nginx UI 容器'] as [string, string, string]
const second = ['Nginx container', 'Nginx 容器', 'Nginx 容器'] as [string, string, string]

export default {
  caption: ['Commands go through Docker, files through shared mounts', '命令经由 Docker 传递，文件通过共享挂载读写', '命令經由 Docker 傳遞，檔案透過共用掛載讀寫'],
  description: [
    'Nginx UI runs in one container and Nginx in another. Nginx UI sends commands to the Nginx container through docker.sock. Both containers mount the same configuration and log directories.',
    'Nginx UI 与 Nginx 分别运行在两个容器中。Nginx UI 通过 docker.sock 向 Nginx 容器发送命令，两个容器挂载相同的配置和日志目录。',
    'Nginx UI 與 Nginx 分別執行在兩個容器中。Nginx UI 透過 docker.sock 向 Nginx 容器傳送命令，兩個容器掛載相同的設定和日誌目錄。',
  ],
  wide: {
    width: 640,
    height: 208,
    groups: [
      { x: 0, y: 0, width: 200, height: 112, title: first },
      { x: 440, y: 0, width: 200, height: 112, title: second },
    ],
    nodes: {
      ui: { ...ui, x: 16, y: 40, width: 168 },
      docker: { ...docker, x: 244, y: 40, width: 152 },
      nginx: { ...nginx, x: 456, y: 40, width: 168 },
      files: { ...files, x: 220, y: 152, width: 200 },
    },
    edges: [
      { from: 'ui.right', to: 'docker.left', kind: 'control' },
      { from: 'docker.right', to: 'nginx.left', kind: 'control' },
      { from: 'ui.bottom', to: 'files.left', kind: 'control' },
      { from: 'nginx.bottom', to: 'files.right' },
    ],
  },
  narrow: {
    width: 272,
    height: 440,
    groups: [
      { x: 0, y: 0, width: 272, height: 112, title: first },
      { x: 0, y: 232, width: 272, height: 112, title: second },
    ],
    nodes: {
      ui: { ...ui, x: 16, y: 40, width: 216 },
      docker: { ...docker, x: 16, y: 144, width: 216 },
      nginx: { ...nginx, x: 16, y: 272, width: 216 },
      files: { ...files, x: 16, y: 384, width: 216 },
    },
    edges: [
      { from: 'ui.bottom', to: 'docker.top', kind: 'control' },
      { from: 'docker.bottom', to: 'nginx.top', kind: 'control', shift: [20, 20] },
      { from: 'ui.right', to: 'files.right', kind: 'control', turn: 254 },
      { from: 'nginx.bottom', to: 'files.top' },
    ],
  },
} satisfies Diagram as Diagram
