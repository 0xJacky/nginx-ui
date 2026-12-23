import type { ManagedUpstreamServer, UpstreamSticky } from '@/api/upstream'

export type ServerState = 'on' | 'drain' | 'down'

/** What a new session cookie starts with. */
export function defaultSticky(): UpstreamSticky {
  return {
    cookie: 'srv_id',
    expires: '',
    domain: '',
    path: '/',
    httponly: true,
    secure: false,
    samesite: 'lax',
  }
}

export function serverState(server: Pick<ManagedUpstreamServer, 'down' | 'drain'>): ServerState {
  if (server.down)
    return 'down'
  return server.drain
    ? 'drain'
    : 'on'
}

export function setServerState(server: Pick<ManagedUpstreamServer, 'down' | 'drain'>, state: ServerState) {
  server.down = state === 'down'
  server.drain = state === 'drain'
}

/** Browsers drop a SameSite=None cookie that is not Secure. */
export function withSameSite(sticky: UpstreamSticky, samesite: UpstreamSticky['samesite']): UpstreamSticky {
  return {
    ...sticky,
    samesite,
    secure: sticky.secure || samesite === 'none',
  }
}
