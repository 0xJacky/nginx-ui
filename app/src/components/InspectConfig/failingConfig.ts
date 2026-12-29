export interface FailingConfig {
  kind: 'site' | 'stream'
  name: string
  line: number
  /** The configuration names a server whose domain nginx could not resolve. */
  isUnresolvedHost: boolean
}

/**
 * Finds the enabled site or stream an nginx error message points at. Nginx ends
 * its messages with the file as it was included and the line, such as
 * `in /etc/nginx/sites-enabled/app:20`.
 */
export function findFailingConfig(message?: string): FailingConfig | undefined {
  const line = message?.split('\n').find(text => text.includes('[emerg]'))
  const match = line?.match(/ in \S.*[/\\](sites|streams)-enabled[/\\]([^/\\]+):(\d+)\s*$/)
  if (!line || !match)
    return undefined
  return {
    kind: match[1] === 'sites'
      ? 'site'
      : 'stream',
    name: match[2],
    line: Number(match[3]),
    isUnresolvedHost: line.includes('host not found in upstream'),
  }
}
