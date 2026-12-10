import type { NgxDirective } from '@/api/ngx'
import { describe, expect, it } from 'vitest'
import { addMissingTLSListens, DEFAULT_LISTEN, hasTLSListen } from '@/views/site/site_edit/composables/listenParams'

const boundListen = ['203.0.113.10:443 ssl', '[2001:db8::1]:443 ssl']

function listens(directives: NgxDirective[]) {
  return directives.filter(v => v.directive === 'listen').map(v => v.params)
}

describe('hasTLSListen', () => {
  it('detects ssl listens on 443 with or without an address', () => {
    expect(hasTLSListen('443 ssl')).toBe(true)
    expect(hasTLSListen('203.0.113.10:443 ssl')).toBe(true)
    expect(hasTLSListen('[2001:db8::1]:443 ssl http2')).toBe(true)
    expect(hasTLSListen('203.0.113.10:80')).toBe(false)
    expect(hasTLSListen('8443 ssl')).toBe(false)
  })
})

describe('addMissingTLSListens', () => {
  it('adds the default listens when no address is configured', () => {
    const directives: NgxDirective[] = [
      { directive: 'listen', params: '80' },
      { directive: 'server_name', params: 'example.com' },
    ]
    addMissingTLSListens(directives)
    expect(listens(directives)).toEqual(['443 ssl', '[::]:443 ssl', '80'])
    expect(DEFAULT_LISTEN.https).toEqual(['443 ssl', '[::]:443 ssl'])
  })

  it('adds the configured addresses', () => {
    const directives: NgxDirective[] = [
      { directive: 'listen', params: '203.0.113.10:80' },
      { directive: 'server_name', params: 'example.com' },
    ]
    addMissingTLSListens(directives, boundListen)
    expect(listens(directives)).toEqual([...boundListen, '203.0.113.10:80'])
  })

  it('keeps an existing TLS listen of each family', () => {
    const directives: NgxDirective[] = [
      { directive: 'listen', params: '443 ssl' },
      { directive: 'server_name', params: 'example.com' },
    ]
    addMissingTLSListens(directives, boundListen)
    expect(listens(directives)).toEqual(['[2001:db8::1]:443 ssl', '443 ssl'])

    const complete: NgxDirective[] = [
      { directive: 'listen', params: '198.51.100.1:443 ssl' },
      { directive: 'listen', params: '[::]:443 ssl' },
    ]
    addMissingTLSListens(complete, boundListen)
    expect(listens(complete)).toEqual(['198.51.100.1:443 ssl', '[::]:443 ssl'])
  })
})
