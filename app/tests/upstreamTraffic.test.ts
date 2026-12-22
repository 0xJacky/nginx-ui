import { describe, expect, test } from 'bun:test'
import { formatErrorRate, formatResponseTime } from '@/views/upstream/trafficFormat'

describe('upstream traffic figures', () => {
  test('response times keep a readable unit', () => {
    expect(formatResponseTime(null)).toBe('-')
    expect(formatResponseTime(0)).toBe('0 ms')
    expect(formatResponseTime(0.0124)).toBe('12 ms')
    expect(formatResponseTime(2.5)).toBe('2.50 s')
  })

  test('a few errors never look like none', () => {
    expect(formatErrorRate(0, 0)).toBe('0%')
    expect(formatErrorRate(0, 10)).toBe('0%')
    expect(formatErrorRate(1, 1_000_000)).toBe('<0.01%')
    expect(formatErrorRate(1, 3)).toBe('33.33%')
    expect(formatErrorRate(10, 10)).toBe('100%')
  })
})
