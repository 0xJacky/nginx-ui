import { describe, expect, test } from 'bun:test'

Object.assign(globalThis, {
  $gettext: (value: string) => value,
})

const { isApiErrorReported, markApiErrorReported } = await import('../src/lib/http/error')

describe('API error reported marker', () => {
  test('unmarked objects are not reported', () => {
    expect(isApiErrorReported({ message: 'failure' })).toBe(false)
  })

  test('marked objects are reported', () => {
    const error = { message: 'failure' }
    markApiErrorReported(error)
    expect(isApiErrorReported(error)).toBe(true)
  })

  test('primitives, null and undefined can never be reported', () => {
    for (const value of ['failure', 42, true, null, undefined]) {
      expect(isApiErrorReported(value)).toBe(false)
      markApiErrorReported(value)
      expect(isApiErrorReported(value)).toBe(false)
    }
  })

  test('marking one object does not affect another', () => {
    const marked = { message: 'first' }
    const other = { message: 'second' }
    markApiErrorReported(marked)
    expect(isApiErrorReported(marked)).toBe(true)
    expect(isApiErrorReported(other)).toBe(false)
  })
})
