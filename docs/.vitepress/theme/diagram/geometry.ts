import type { DiagramEdge, DiagramLayout, DiagramNode, Side } from './types'

export const nodeHeight = 56
const cornerRadius = 10
const arrowGap = 3

type Point = [x: number, y: number]

function port(node: DiagramNode, side: Side, gap: number, shift = 0): Point {
  const sideways = side === 'left' || side === 'right'
  const middleX = node.x + node.width / 2 + (sideways ? 0 : shift)
  const middleY = node.y + nodeHeight / 2 + (sideways ? shift : 0)
  switch (side) {
    case 'top': return [middleX, node.y - gap]
    case 'bottom': return [middleX, node.y + nodeHeight + gap]
    case 'left': return [node.x - gap, middleY]
    case 'right': return [node.x + node.width + gap, middleY]
  }
}

function pointsOf(edge: DiagramEdge, layout: DiagramLayout): Point[] {
  const [fromName, fromSide] = edge.from.split('.') as [string, Side]
  const [toName, toSide] = edge.to.split('.') as [string, Side]
  const start = port(layout.nodes[fromName], fromSide, edge.both ? arrowGap : 0, edge.shift?.[0])
  const end = port(layout.nodes[toName], toSide, arrowGap, edge.shift?.[1])
  const startsSideways = fromSide === 'left' || fromSide === 'right'
  const endsSideways = toSide === 'left' || toSide === 'right'

  if (edge.rail !== undefined)
    return [[edge.rail, start[1]], [edge.rail, end[1]], end]
  if (start[0] === end[0] || start[1] === end[1])
    return [start, end]
  // One corner
  if (startsSideways !== endsSideways)
    return [start, startsSideways ? [end[0], start[1]] : [start[0], end[1]], end]
  // Two corners
  if (startsSideways) {
    const x = edge.turn ?? (start[0] + end[0]) / 2
    return [start, [x, start[1]], [x, end[1]], end]
  }
  const y = edge.turn ?? (start[1] + end[1]) / 2
  return [start, [start[0], y], [end[0], y], end]
}

function towards(from: Point, to: Point, distance: number): Point {
  const length = Math.hypot(to[0] - from[0], to[1] - from[1])
  const share = Math.min(distance, length / 2) / length
  return [from[0] + (to[0] - from[0]) * share, from[1] + (to[1] - from[1]) * share]
}

export function routeEdge(edge: DiagramEdge, layout: DiagramLayout) {
  const points = pointsOf(edge, layout)
  let path = `M${points[0]}`
  for (let i = 1; i < points.length - 1; i++) {
    path += `L${towards(points[i], points[i - 1], cornerRadius)}`
    path += `Q${points[i]} ${towards(points[i], points[i + 1], cornerRadius)}`
  }
  const last = points[points.length - 1]
  path += `L${last}`

  const before = points[points.length - 2]
  return {
    path,
    label: edge.labelAt ?? [(before[0] + last[0]) / 2, (before[1] + last[1]) / 2] as Point,
  }
}
