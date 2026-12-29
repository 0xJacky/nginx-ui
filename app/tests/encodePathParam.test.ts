import { Buffer } from 'node:buffer'
import { describe, expect, test } from 'bun:test'
import { encodePathParam, normalizeRequestUrl, PATH_PARAMS_BY_URL } from '../src/lib/helper/encodePathParam'

function decode(param: string) {
  return Buffer.from(param.slice('b64_'.length), 'base64url').toString('utf8')
}

describe('path parameters', () => {
  test('nothing that looks like a path is left in the URL', () => {
    for (const path of [
      '/var/log/nginx/access.log',
      '../../etc/passwd',
      'conf.d/ä 站点?.conf',
      '???>>>',
      '',
    ]) {
      const param = encodePathParam(path)
      expect(param).toMatch(/^b64_[\w-]*$/)
      expect(decode(param)).toBe(path)
    }
  })

  test('a request finds its parameters with a query, a trailing slash or no leading one', () => {
    for (const url of [
      '/config',
      'config',
      '/config/',
      '/config?path=x',
      'config/?path=x',
    ])
      expect(PATH_PARAMS_BY_URL[normalizeRequestUrl(url)]).toEqual(['path'])
    expect(normalizeRequestUrl(undefined)).toBe('')
    // Its `path` is the key of a setting and has to arrive as it is.
    expect(PATH_PARAMS_BY_URL[normalizeRequestUrl('/settings/protected')]).toBeUndefined()
  })
})
