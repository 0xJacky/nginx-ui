/** English, Simplified Chinese, Traditional Chinese. One string stands for all three. */
export type Text = string | [en: string, zhCN: string, zhTW: string]

export type IconName =
  | 'address' | 'app' | 'browser' | 'certificate' | 'cloud' | 'container' | 'controller' | 'database'
  | 'directory' | 'files' | 'key' | 'nginx' | 'nodes' | 'split' | 'tunnel' | 'ui' | 'users'

export interface DiagramNode {
  x: number
  y: number
  width: number
  icon: IconName
  title: Text
  detail?: Text
}

export interface DiagramGroup {
  x: number
  y: number
  width: number
  height: number
  title: Text
  /** Set on the right when a line comes in at the top left. */
  titleAtEnd?: boolean
  /** Inside another group */
  nested?: boolean
}

export type Side = 'top' | 'right' | 'bottom' | 'left'

export interface DiagramEdge {
  /** `node.side`, such as `browser.right` */
  from: `${string}.${Side}`
  to: `${string}.${Side}`
  /** `traffic` is what visitors send, `control` is what Nginx UI does. */
  kind?: 'traffic' | 'control'
  dashed?: boolean
  /** Arrowheads at both ends */
  both?: boolean
  label?: Text
  /** Where the line turns: x for a line that starts sideways, y for one that starts up or down. */
  turn?: number
  /** Moves the two ends along their sides, away from the middle. */
  shift?: [from: number, to: number]
  /** For a tree: the line leaves the bottom of the node at this x and goes straight down. */
  rail?: number
  /** Center of the label. Defaults to the middle of the last straight part. */
  labelAt?: [x: number, y: number]
}

export interface DiagramLayout {
  width: number
  height: number
  groups?: DiagramGroup[]
  nodes: Record<string, DiagramNode>
  edges: DiagramEdge[]
}

export interface Diagram {
  caption: Text
  /** Says in words what the picture shows, for screen readers. */
  description: Text
  /** For the text column, 688 wide */
  wide: DiagramLayout
  /** For phones, 328 wide */
  narrow: DiagramLayout
}
