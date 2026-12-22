const MONITOR_PROTOCOLS = ['http', 'https', 'grpc', 'grpcs']

/** Protocol a monitor of the URL is checked with. */
export function monitorProtocol(url: string): string {
  return url.trim().split('://', 1)[0].toLowerCase()
}

/** Reports whether the API accepts the URL for a monitor. */
export function isMonitorURL(value: string): boolean {
  const url = value.trim()
  if (!MONITOR_PROTOCOLS.includes(monitorProtocol(url)) || url.includes('#'))
    return false
  try {
    const parsed = new URL(url)
    return parsed.hostname !== '' && !parsed.username && !parsed.password
  }
  catch {
    return false
  }
}
