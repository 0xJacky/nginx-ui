import { describe, expect, test } from 'bun:test'
import { defaultSticky, serverState, setServerState, stickyCookieName, withSameSite } from '@/views/upstream/sticky'

describe('server state', () => {
  test('down wins over drain', () => {
    expect(serverState({ down: false, drain: false })).toBe('on')
    expect(serverState({ down: false, drain: true })).toBe('drain')
    expect(serverState({ down: true, drain: true })).toBe('down')
  })

  test('sets exactly one flag', () => {
    const server = { down: true, drain: false }
    setServerState(server, 'drain')
    expect(server).toEqual({ down: false, drain: true })
    setServerState(server, 'down')
    expect(server).toEqual({ down: true, drain: false })
    setServerState(server, 'on')
    expect(server).toEqual({ down: false, drain: false })
  })
})

describe('session cookie', () => {
  test('starts with safe attributes and without Secure', () => {
    expect(defaultSticky()).toMatchObject({
      httponly: true,
      secure: false,
      samesite: 'lax',
      path: '/',
      expires: '',
    })
  })

  test('is named after the group', () => {
    expect(stickyCookieName('api')).toBe('srv_api')
    expect(stickyCookieName(' ')).toBe('srv_id')
    expect(stickyCookieName('a'.repeat(64))).toHaveLength(64)
  })

  test('SameSite=None turns Secure on, other values leave it', () => {
    expect(withSameSite(defaultSticky(), 'none').secure).toBe(true)
    expect(withSameSite(defaultSticky(), 'strict').secure).toBe(false)
    expect(withSameSite({
      ...defaultSticky(),
      secure: true,
    }, 'lax').secure).toBe(true)
  })
})
