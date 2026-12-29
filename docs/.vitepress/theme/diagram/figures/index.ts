import type { Diagram } from '../types'
import certificate from './certificate'
import cluster from './cluster'
import reverseProxy from './reverse-proxy'

export const figures: Record<string, Diagram> = {
  'certificate': certificate,
  'cluster': cluster,
  'reverse-proxy': reverseProxy,
}
