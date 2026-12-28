import type { InspectPoint } from '@/api/inspect'
import { describe, expect, test } from 'bun:test'
import { compactFilter } from '@/api/inspect'
import { buildTimeOption } from '@/views/inspect/chartOptions'
import { DEFAULT_RANGE, fieldsFromQuery, rangeFromQuery, transfersQuery, windowFromQuery } from '@/views/inspect/composables/useInspectFilter'
import { formatFor, formatTimeAs } from '@/views/inspect/composables/useTimeFormat'
import { addressScope, countryFlag, countryLabel, formatMs, formatPercent, statusDescription, statusLabel } from '@/views/inspect/labels'
import { compactWhere, conditionCount, needsAdmin, offeredFields, whereSummary } from '@/views/inspect/where'

Object.assign(globalThis, {
  $gettext: (text: string, params: Record<string, string> = {}) =>
    text.replace(/%\{(\w+)\}/g, (_: string, key: string) => params[key]),
})

// The option types are unions of every chart and axis, so read them loosely here.
// eslint-disable-next-line ts/no-explicit-any
type Loose = any

describe('fieldsFromQuery', () => {
  test('reads the fields a drill-down puts in the query', () => {
    expect(fieldsFromQuery({
      host: 'example.com',
      status: '5xx',
      server_port: '443',
      flagged: 'true',
      kind: 'stream',
      min_severity: 'high',
    })).toEqual({
      host: 'example.com',
      status: '5xx',
      server_port: 443,
      flagged: true,
      kind: 'stream',
      min_severity: 'high',
    })
  })

  test('drops empty and invalid values and keys it does not know', () => {
    expect(fieldsFromQuery({
      host: '',
      server_port: 'abc',
      min_duration_ms: '-5',
      flagged: 'false',
      kind: 'ftp',
      range: '24h',
      unknown: 'x',
    })).toEqual({})
  })

  test('takes the first of repeated values', () => {
    expect(fieldsFromQuery({
      client: ['203.0.113.1', '203.0.113.2'],
    })).toEqual({ client: '203.0.113.1' })
  })
})

describe('rangeFromQuery', () => {
  test('accepts the presets only', () => {
    expect(rangeFromQuery({ range: '24h' })).toBe('24h')
    expect(rangeFromQuery({ range: '2y' })).toBe(DEFAULT_RANGE)
    expect(rangeFromQuery({})).toBe(DEFAULT_RANGE)
  })
})

describe('compactFilter', () => {
  test('keeps only the fields that select something', () => {
    expect(compactFilter({
      host: 'a',
      client: '',
      flagged: false,
      server_port: 0,
      from: 10,
    }))
      .toEqual({ host: 'a', server_port: 0, from: 10 })
  })
})

describe('labels', () => {
  test('formats durations, ratios and flags', () => {
    expect(formatMs(12.4)).toBe('12 ms')
    expect(formatMs(1500)).toBe('1.50 s')
    expect(formatPercent(0)).toBe('0%')
    expect(formatPercent(0.0004)).toBe('<0.1%')
    expect(formatPercent(0.0123)).toBe('1.2%')
    expect(countryFlag('de')).toBe('🇩🇪')
    expect(countryFlag('')).toBe('')
    expect(countryLabel('de', 'en')).toBe('🇩🇪 Germany (DE)')
    expect(countryLabel('', 'en')).toBe('')
  })
})

describe('buildTimeOption', () => {
  const points: InspectPoint[] = [
    {
      time: 60,
      requests: 10,
      status_2xx: 6,
      status_3xx: 1,
      status_4xx: 2,
      status_5xx: 1,
      bytes_sent: 0,
      avg_ms: 12.6,
      p95_ms: 40,
      findings: 3,
    },
  ]
  const labels = {
    status_2xx: '2xx',
    status_3xx: '3xx',
    status_4xx: '4xx',
    status_5xx: '5xx',
    avg_ms: 'avg',
    p95_ms: 'p95',
    findings: 'f',
  }

  test('stacks the status classes in order on one axis', () => {
    const option = buildTimeOption('traffic', points, false, labels) as Loose
    expect(option.series.map((s: Loose) => s.name)).toEqual(['2xx', '3xx', '4xx', '5xx'])
    expect(option.series.every((s: Loose) => s.stack === 'status')).toBe(true)
    expect(option.series[3].data).toEqual([
      [60000, 1],
    ])
    expect(Array.isArray(option.yAxis)).toBe(false)
  })

  test('uses the dark steps of the palette on the dark theme', () => {
    const light = buildTimeOption('traffic', points, false, labels) as Loose
    const dark = buildTimeOption('traffic', points, true, labels) as Loose
    expect(light.color).not.toEqual(dark.color)
  })

  test('draws latency as lines and findings as one series without a legend', () => {
    const latency = buildTimeOption('latency', points, false, labels) as Loose
    expect(latency.series.map((s: Loose) => s.type)).toEqual(['line', 'line'])
    expect(latency.series[0].data).toEqual([
      [60000, 13],
    ])
    const findings = buildTimeOption('findings', points, false, labels) as Loose
    expect(findings.series).toHaveLength(1)
    expect(findings.legend).toBeUndefined()
  })
})

describe('statusLabel', () => {
  test('names well-known codes and keeps others bare', () => {
    expect(statusLabel(404)).toBe('404 Not Found')
    expect(statusLabel('499')).toBe('499 Client Closed Request (nginx)')
    expect(statusLabel(299)).toBe('299')
    expect(statusLabel(0)).toBe('')
  })

  test('describes an unknown code as Unknown, and no status as nothing', () => {
    expect(statusDescription(404)).toBe('Not Found')
    expect(statusDescription(299)).toBe('Unknown')
    expect(statusDescription(0)).toBe('')
  })
})

describe('addressScope', () => {
  test('tells loopback, internal, VPN and link-local addresses apart', () => {
    expect(addressScope('127.0.0.1')).toBe('loopback')
    expect(addressScope('::1')).toBe('loopback')
    expect(addressScope('10.1.2.3')).toBe('internal')
    expect(addressScope('172.16.0.1')).toBe('internal')
    expect(addressScope('172.32.0.1')).toBe('')
    expect(addressScope('192.168.1.10')).toBe('internal')
    expect(addressScope('fd12:3456::1')).toBe('internal')
    expect(addressScope('fc::1')).toBe('')
    expect(addressScope('100.64.0.1')).toBe('vpn')
    expect(addressScope('100.128.0.1')).toBe('')
    expect(addressScope('fd7a:115c:a1e0::1')).toBe('vpn')
    expect(addressScope('169.254.1.1')).toBe('link-local')
    expect(addressScope('fe80::1%eth0')).toBe('link-local')
    expect(addressScope('::ffff:192.168.0.1')).toBe('internal')
    expect(addressScope('8.8.8.8')).toBe('')
    expect(addressScope('2001:db8::1')).toBe('')
  })
})

describe('formatTimeAs', () => {
  test('formats in UTC and leaves empty values empty', () => {
    expect(formatTimeAs(Date.UTC(2026, 0, 31, 13, 5, 9), 'utc')).toBe('2026-01-31 13:05:09 UTC')
    expect(formatTimeAs(0, 'datetime')).toBe('')
  })

  test('writes the date in the chosen date format', () => {
    const time = Date.UTC(2026, 0, 31, 13, 5, 9)
    expect(formatTimeAs(time, 'utc', 'us')).toBe('01/31/2026 13:05:09 UTC')
    expect(formatTimeAs(time, 'utc', 'eu')).toBe('31/01/2026 13:05:09 UTC')
    expect(formatTimeAs(time, 'utc', 'us_medium')).toBe('Jan 31, 2026 13:05:09 UTC')
  })
})

describe('windowFromQuery', () => {
  test('reads a fixed window and refuses a reversed or partial one', () => {
    expect(windowFromQuery({ from: '100', to: '160' })).toEqual({ from: 100, to: 160 })
    expect(windowFromQuery({ from: '160', to: '100' })).toBeNull()
    expect(windowFromQuery({ from: '100' })).toBeNull()
    expect(fieldsFromQuery({ min_bytes_received: '1048576' }).min_bytes_received).toBe(1048576)
  })
})

describe('where', () => {
  test('summarises groups and drops empty conditions', () => {
    const w = compactWhere({
      op: 'and',
      groups: [
        {
          op: 'or',
          conditions: [
            { field: 'status', operator: 'eq', value: '4xx' },
            { field: 'path', operator: 'contains', value: 'admin' },
          ],
        },
        {
          op: 'and',
          conditions: [
            { field: 'host', operator: 'eq', value: 'a.example' },
            { field: 'client', operator: 'eq', value: ' ' },
          ],
        },
        {
          op: 'and',
          conditions: [
            { field: 'host', operator: 'eq', value: '' },
          ],
        },
      ],
    })
    expect(w?.groups).toHaveLength(2)
    const raw = JSON.stringify(w)
    expect(whereSummary(raw)).toBe('(Status is 4xx or Path contains admin) and Host is a.example')
    expect(conditionCount(raw)).toBe(3)
    expect(compactWhere({
      op: 'and',
      groups: [
        { op: 'and', conditions: [] },
      ],
    })).toBeNull()
    expect(whereSummary('{bad')).toBe('')
    expect(fieldsFromQuery({ where: raw }).where).toBe(raw)
  })
})

describe('transfersQuery', () => {
  test('opens the requests that ended from the bucket on, largest first', () => {
    // 12:05:30 in a window up to 13:00, with 5-minute buckets.
    const q = transfersQuery({ host: 'a.example', range: '1h' }, { to: 46800 }, 43530_000, 300, 'bytes_sent')
    expect(q).toEqual({
      host: 'a.example',
      range: '1h',
      from: 43500,
      to: 46800,
      sort: 'bytes',
      order: 'desc',
    })
  })

  test('sorts by the received bytes for that series and keeps a whole bucket', () => {
    const q = transfersQuery({}, { to: 43510 }, 43530_000, 300, 'bytes_received')
    expect(q).toMatchObject({ from: 43500, to: 43800, sort: 'received' })
  })
})

describe('completed data', () => {
  test('a click on a completed bucket opens just the requests that ended in it', () => {
    const q = transfersQuery({}, { to: 46800 }, 43530_000, 300, 'completed_received', 'completed')
    expect(q).toMatchObject({
      from: 43500,
      to: 43800,
      sort: 'received',
      order: 'desc',
    })
  })

  test('the completed chart plots the whole sizes as bars', () => {
    const point = {
      time: 60,
      requests: 1,
      status_2xx: 1,
      status_3xx: 0,
      status_4xx: 0,
      status_5xx: 0,
      bytes_sent: 10,
      completed_sent: 600,
      completed_received: 4,
      avg_ms: 0,
      p95_ms: 0,
      findings: 0,
    }
    const option = buildTimeOption('completed', [point], false, { completed_sent: 'Sent', completed_received: 'Received' })
    const series = option.series as { id: string, type: string, data: [number, number][] }[]
    expect(series.map(s => [s.id, s.type, s.data[0][1]])).toEqual([
      ['completed_sent', 'bar', 600],
      ['completed_received', 'bar', 4],
    ])
  })
})

describe('what read-only users can query', () => {
  test('paths and user agents are not offered', () => {
    expect(offeredFields([
      'host',
      'path',
      'path_like',
      'user_agent',
      'client',
    ], true)).toEqual(['host', 'client'])
    expect(offeredFields(['host', 'path'], false)).toEqual(['host', 'path'])
  })

  test('a filter on one is recognized, also among the conditions', () => {
    const where = (field: string) => JSON.stringify({
      op: 'or',
      groups: [
        {
          op: 'and',
          conditions: [
            { field: 'host', operator: 'eq', value: 'a' },
            { field, operator: 'prefix', value: '/a' },
          ],
        },
      ],
    })
    expect(needsAdmin({})).toBe(false)
    expect(needsAdmin({ client: '203.0.113.9', status: '4xx' })).toBe(false)
    expect(needsAdmin({ path: '/login' })).toBe(true)
    expect(needsAdmin({ path_like: 'admin' })).toBe(true)
    expect(needsAdmin({ user_agent: 'curl/8' })).toBe(true)
    expect(needsAdmin({
      where: where('path'),
    })).toBe(true)
    expect(needsAdmin({
      where: where('user_agent'),
    })).toBe(true)
    expect(needsAdmin({
      where: where('client'),
    })).toBe(false)
  })
})

describe('times of another day', () => {
  test('show their date', () => {
    const now = new Date(2026, 11, 28, 17, 0, 0).getTime()
    expect(formatFor(now - 3600_000, 'time', now)).toBe('time')
    expect(formatFor(now + 24 * 3600_000, 'time', now)).toBe('datetime')
    expect(formatFor(now + 24 * 3600_000, 'relative', now)).toBe('relative')
    expect(formatFor(undefined, 'time', now)).toBe('time')
  })
})
