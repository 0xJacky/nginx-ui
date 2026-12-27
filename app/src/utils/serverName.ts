import type { NgxDirective, NgxServer } from '@/api/ngx'
import { normalizeDnsName } from './dnsRecordMatching'
import { toUnicodeDomain } from './idnDomain'

const PARAMETER = /"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|[^\s"';]+/g
const SERVER_NAME_STATEMENT = /(?<=^|[\s;{}])server_name\s((?:"(?:\\.|[^"\\])*"|'(?:\\.|[^'\\])*'|[^;"'])*);/g
const COMMENT = /(?<=^|[\s;{}])#.*$/gm

function splitServerNames(params: string): string[] {
  return (params.match(PARAMETER) ?? []).map(name => name.replace(/^(["'])(.*)\1$/, '$2'))
}

/** All server_name directives of all server blocks, in the order of the file. */
export function findServerNameDirectives(servers: NgxServer[] | undefined): NgxDirective[] {
  return (servers ?? []).flatMap(server =>
    (server.directives ?? []).filter(directive => directive.directive === 'server_name'))
}

export function serverNamesOf(directives: NgxDirective[]): string[] {
  return directives.flatMap(directive => splitServerNames(directive.params))
}

/** The names of all server_name directives in the text of a configuration file. */
export function serverNamesInText(content: string): string[] {
  return [
    ...content.replace(COMMENT, '').matchAll(SERVER_NAME_STATEMENT),
  ]
    .flatMap(([, params]) => splitServerNames(params))
}

/** One spelling for the Unicode and punycode forms of a name. */
function comparableName(name: string): string {
  return toUnicodeDomain(normalizeDnsName(name))
}

/** Whether Nginx picks this server name for the host, by its matching rules. */
function matchesServerName(serverName: string, host: string): boolean {
  if (serverName.startsWith('~')) {
    try {
      // PCRE also knows (?i) and (?P<name>…), which JavaScript does not.
      const source = serverName.slice(1).replace(/^\(\?i\)/, '').replaceAll('(?P<', '(?<')
      return new RegExp(source, 'i').test(host)
    }
    catch {
      return false
    }
  }

  const pattern = comparableName(serverName)
  const name = comparableName(host)
  if (pattern.startsWith('*.'))
    return name.endsWith(pattern.slice(1))
  if (pattern.startsWith('.'))
    return name === pattern.slice(1) || name.endsWith(pattern)
  if (pattern.endsWith('.*'))
    return name.startsWith(pattern.slice(0, -1))
  return name === pattern
}

/**
 * The names no server name covers yet, each one once. A name that a wildcard or
 * regex covers is not missing: an exact name takes precedence over both, so
 * adding it could move its requests to another server block or leave the
 * captures of the regex empty.
 */
export function missingServerNames(serverNames: string[], names: string[]): string[] {
  return [
    ...new Set(names),
  ].filter(name =>
    !serverNames.some(serverName => matchesServerName(serverName, name)))
}

/**
 * The directive that takes a new name: the first one that names a host. A block
 * with only "_" or "" usually rejects requests for unknown hosts, so it is used
 * only when there is no other.
 */
export function findHostDirective(directives: NgxDirective[]): NgxDirective | undefined {
  return directives.find(({ params }) => splitServerNames(params).some(name => name !== '' && name !== '_'))
    ?? directives.find(({ params }) => params.trim() !== '')
}

/**
 * Appends names and leaves the ones that are there as they are written. Only a
 * semicolon typed at the end goes, because the names would follow it.
 */
export function addServerNames(directive: NgxDirective, names: string[]) {
  directive.params = [
    directive.params.replace(/[\s;]+$/, '').trimStart(),
    ...names,
  ].filter(Boolean).join(' ')
}

/**
 * The name of a DNS record for the first server name inside the domain, such as
 * "www", "*" or "@". Undefined when no server name belongs to the domain.
 */
export function findRecordName(serverNames: string[], domain: string): string | undefined {
  const domainLength = domain.split('.').length
  for (const serverName of serverNames) {
    if (serverName.startsWith('~'))
      continue
    const labels = normalizeDnsName(serverName).replace(/^\./, '').split('.')
    if (comparableName(labels.slice(-domainLength).join('.')) === comparableName(domain))
      return labels.slice(0, -domainLength).join('.') || '@'
  }
}
