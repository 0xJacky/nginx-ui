import { describe, expect, test } from 'bun:test'
import { isMonitorURL, monitorProtocol } from '../src/views/dashboard/siteMonitor'

describe('site monitor URLs', () => {
  test('accepts absolute URLs of the supported protocols', () => {
    for (const url of [
      'https://example.com',
      ' http://127.0.0.1:8080/up?full=1 ',
      'grpcs://api.example.com:443',
      'HTTPS://example.com',
      'http://[::1]:9000/',
    ])
      expect(isMonitorURL(url)).toBe(true)
  })

  test('refuses what the API refuses', () => {
    for (const url of [
      '',
      'example.com',
      'ftp://example.com',
      'https://',
      'https://user:pw@example.com',
      'https://example.com/#top',
      'http://example.com:99999',
    ])
      expect(isMonitorURL(url)).toBe(false)
  })

  test('takes the protocol from the URL', () => {
    expect(monitorProtocol('HTTPS://example.com')).toBe('https')
    expect(monitorProtocol('grpc://example.com')).toBe('grpc')
  })
})
