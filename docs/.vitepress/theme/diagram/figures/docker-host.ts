import type { Diagram } from '../types'

const ui = { icon: 'ui', title: 'Nginx UI' } as const
const nginx = { icon: 'nginx', title: 'Nginx', detail: ['commands over SSH', '通过 SSH 执行命令', '透過 SSH 執行命令'] } as const
const files = { icon: 'files', title: ['Configuration, logs', '配置、日志', '設定、日誌'], detail: ['SFTP or a mount', '通过 SFTP 或挂载读写', '透過 SFTP 或掛載讀寫'] } as const
const host = ['Host', '宿主机', '宿主機'] as [string, string, string]
const container = ['Docker container', 'Docker 容器', 'Docker 容器'] as [string, string, string]

export default {
  caption: ['Nginx UI runs in a container and manages the Nginx on the host', 'Nginx UI 运行在容器中，管理宿主机上的 Nginx', 'Nginx UI 執行在容器中，管理宿主機上的 Nginx'],
  description: [
    'On one host, Nginx UI runs in a Docker container. It sends commands to the Nginx on the host over SSH, and reads and writes the configuration and logs over SFTP or a mount.',
    '在同一台宿主机上，Nginx UI 运行在 Docker 容器中。它通过 SSH 向宿主机上的 Nginx 发送命令，并通过 SFTP 或挂载读写配置和日志。',
    '在同一台宿主機上，Nginx UI 執行在 Docker 容器中。它透過 SSH 向宿主機上的 Nginx 傳送命令，並透過 SFTP 或掛載讀寫設定和日誌。',
  ],
  wide: {
    width: 640,
    height: 184,
    groups: [
      { x: 0, y: 0, width: 640, height: 184, title: host },
      { x: 16, y: 48, width: 256, height: 112, title: container, nested: true },
    ],
    nodes: {
      ui: { ...ui, x: 32, y: 88, width: 224 },
      nginx: { ...nginx, x: 392, y: 40, width: 232 },
      files: { ...files, x: 392, y: 112, width: 232 },
    },
    edges: [
      { from: 'ui.right', to: 'nginx.left', kind: 'control', turn: 332 },
      { from: 'ui.right', to: 'files.left', kind: 'control', turn: 332 },
    ],
  },
  narrow: {
    width: 280,
    height: 324,
    groups: [
      { x: 0, y: 0, width: 280, height: 324, title: host },
      { x: 16, y: 40, width: 248, height: 112, title: container, nested: true },
    ],
    nodes: {
      ui: { ...ui, x: 32, y: 80, width: 216 },
      nginx: { ...nginx, x: 68, y: 180, width: 196 },
      files: { ...files, x: 68, y: 252, width: 196 },
    },
    edges: [
      { from: 'ui.bottom', to: 'nginx.left', kind: 'control', rail: 48 },
      { from: 'ui.bottom', to: 'files.left', kind: 'control', rail: 48 },
    ],
  },
} satisfies Diagram as Diagram
