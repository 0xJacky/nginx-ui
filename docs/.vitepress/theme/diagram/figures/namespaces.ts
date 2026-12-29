import type { Diagram } from '../types'

const siteA = { icon: 'app', title: ['Site A', '站点 A', '網站 A'], detail: ['in a namespace', '属于命名空间', '屬於命名空間'] } as const
const siteB = { icon: 'app', title: ['Site B', '站点 B', '網站 B'], detail: ['nodes chosen on the site', '在站点上选择节点', '在網站上選擇節點'] } as const
const node1 = { icon: 'ui', title: ['Node 1', '节点 1', '節點 1'], detail: ['receives A', '接收 A', '接收 A'] } as const
const node2 = { icon: 'ui', title: ['Node 2', '节点 2', '節點 2'], detail: ['receives A and B', '接收 A 和 B', '接收 A 和 B'] } as const
const node3 = { icon: 'ui', title: ['Node 3', '节点 3', '節點 3'], detail: ['receives B', '接收 B', '接收 B'] } as const
const main = ['Main node', '主节点', '主節點'] as [string, string, string]

export default {
  caption: ['Nodes 1 and 2 are the sync nodes of the namespace, 2 and 3 are chosen on site B', '节点 1、2 是命名空间的同步节点，节点 2、3 由站点 B 自行选择', '節點 1、2 是命名空間的同步節點，節點 2、3 由網站 B 自行選擇'],
  description: [
    'On the main node, site A belongs to a namespace and goes to nodes 1 and 2, the sync nodes of the namespace. Site B has no namespace and goes to nodes 2 and 3, which are chosen on the site itself.',
    '在主节点上，站点 A 属于一个命名空间，会发送到该命名空间的同步节点，即节点 1 和节点 2。站点 B 不属于任何命名空间，会发送到它自己选择的节点 2 和节点 3。',
    '在主節點上，網站 A 屬於一個命名空間，會傳送到該命名空間的同步節點，即節點 1 和節點 2。網站 B 不屬於任何命名空間，會傳送到它自己選擇的節點 2 和節點 3。',
  ],
  wide: {
    width: 640,
    height: 208,
    groups: [{ x: 0, y: 0, width: 264, height: 208, title: main }],
    nodes: {
      siteA: { ...siteA, x: 16, y: 44, width: 232 },
      siteB: { ...siteB, x: 16, y: 132, width: 232 },
      node1: { ...node1, x: 448, y: 0, width: 192 },
      node2: { ...node2, x: 448, y: 76, width: 192 },
      node3: { ...node3, x: 448, y: 152, width: 192 },
    },
    edges: [
      { from: 'siteA.right', to: 'node1.left', kind: 'control', turn: 348 },
      { from: 'siteA.right', to: 'node2.left', kind: 'control', turn: 348, shift: [0, -8] },
      { from: 'siteB.right', to: 'node2.left', kind: 'control', turn: 348, shift: [0, 8] },
      { from: 'siteB.right', to: 'node3.left', kind: 'control', turn: 348 },
    ],
  },
  narrow: {
    width: 280,
    height: 428,
    nodes: {
      siteA: { ...siteA, x: 0, y: 0, width: 240 },
      node1: { ...node1, x: 48, y: 76, width: 232 },
      node2: { ...node2, x: 48, y: 144, width: 232 },
      siteB: { ...siteB, x: 0, y: 228, width: 240 },
      node2b: { ...node2, x: 48, y: 304, width: 232 },
      node3: { ...node3, x: 48, y: 372, width: 232 },
    },
    edges: [
      { from: 'siteA.bottom', to: 'node1.left', kind: 'control', rail: 24 },
      { from: 'siteA.bottom', to: 'node2.left', kind: 'control', rail: 24 },
      { from: 'siteB.bottom', to: 'node2b.left', kind: 'control', rail: 24 },
      { from: 'siteB.bottom', to: 'node3.left', kind: 'control', rail: 24 },
    ],
  },
} satisfies Diagram as Diagram
