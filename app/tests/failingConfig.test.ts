import { describe, expect, test } from 'bun:test'
import { findFailingConfig } from '../src/components/InspectConfig/failingConfig'

describe('findFailingConfig', () => {
  test('names the site whose upstream host cannot be resolved', () => {
    const output = 'nginx: [warn] conflicting server name "a" in /etc/nginx/sites-enabled/other:3\n'
      + 'nginx: [emerg] host not found in upstream "abc:80" in /etc/nginx/sites-enabled/app.example.com:20\n'
      + 'nginx: configuration file /etc/nginx/nginx.conf test failed\n'
    expect(findFailingConfig(output)).toEqual({
      kind: 'site',
      name: 'app.example.com',
      line: 20,
      isUnresolvedHost: true,
    })
  })

  test('names a stream and keeps spaces in its name', () => {
    expect(findFailingConfig('nginx: [emerg] unknown directive "x" in /etc/nginx/streams-enabled/my db:4'))
      .toEqual({
        kind: 'stream',
        name: 'my db',
        line: 4,
        isUnresolvedHost: false,
      })
  })

  test('ignores files that are not a site or a stream', () => {
    expect(findFailingConfig('nginx: [emerg] unknown directive "x" in /etc/nginx/nginx.conf:4')).toBeUndefined()
    expect(findFailingConfig('nginx: [emerg] unknown directive "x" in /etc/nginx/sites-enabled/shared/x.conf:4')).toBeUndefined()
    expect(findFailingConfig(undefined)).toBeUndefined()
  })
})
