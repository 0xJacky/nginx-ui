import type { Diagram } from '../types'
import behindProxy from './behind-proxy'
import certificate from './certificate'
import cluster from './cluster'
import dockerHost from './docker-host'
import dockerImage from './docker-image'
import highAvailability from './high-availability'
import ingress from './ingress'
import inspection from './inspection'
import kubernetes from './kubernetes'
import ldap from './ldap'
import namespaces from './namespaces'
import reverseProxy from './reverse-proxy'
import stream from './stream'
import twoContainers from './two-containers'
import upstream from './upstream'

/** `<Diagram name="…" />` in a page draws one of these. */
export const figures: Record<string, Diagram> = {
  'behind-proxy': behindProxy,
  'certificate': certificate,
  'cluster': cluster,
  'docker-host': dockerHost,
  'docker-image': dockerImage,
  'high-availability': highAvailability,
  'ingress': ingress,
  'inspection': inspection,
  'kubernetes': kubernetes,
  'ldap': ldap,
  'namespaces': namespaces,
  'reverse-proxy': reverseProxy,
  'stream': stream,
  'two-containers': twoContainers,
  'upstream': upstream,
}
