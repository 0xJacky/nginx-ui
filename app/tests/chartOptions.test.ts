import type { LineSeriesOption } from 'echarts/charts'
import type { DailyStats, HourlyStats } from '@/api/nginx_log'
import { describe, expect, test } from 'bun:test'
import { buildAreaOption, buildRadialOption, formatAxisTime, niceAxisMax, withAlpha } from '@/components/Chart/options'
import { buildDailyOption, buildHourlyOption, buildHourlyStats, dailyLabelInterval } from '@/views/nginx_log/dashboard/chartOptions'

// The option types are unions of every chart and axis, so read them loosely here.
// eslint-disable-next-line ts/no-explicit-any
type Loose = any

const labels = { title: 'Title', xAxis: 'X', yAxis: 'Y' }

function samples(values: number[], start = Date.UTC(2026, 11, 16)) {
  return values.map((y, index) => ({
    x: new Date(start + index * 1000).toISOString(),
    y,
  }))
}

describe('niceAxisMax', () => {
  test('rounds up to four equal readable steps', () => {
    expect(niceAxisMax(122)).toBe(200)
    expect(niceAxisMax(8)).toBe(8)
    expect(niceAxisMax(9)).toBe(10)
    expect(niceAxisMax(1_500_000)).toBe(2_000_000)
  })

  test('never goes below a step of one', () => {
    for (const value of [0, 0.3, 4, -Infinity, Number.NaN])
      expect(niceAxisMax(value)).toBe(4)
  })
})

describe('formatAxisTime', () => {
  const value = new Date(2026, 11, 6, 9, 5, 3).getTime()

  test('shows the local time, and the day for a long axis', () => {
    expect(formatAxisTime(value, 100_000)).toBe('09:05:03')
    expect(formatAxisTime(value, 48 * 3600 * 1000)).toBe('12-6 09:05')
  })
})

describe('buildAreaOption', () => {
  test('keeps every sample and is never animated', () => {
    const option = buildAreaOption({
      series: [
        {
          name: 'Receive',
          data: samples([1, 2, 3]),
        },
        {
          name: 'Send',
          data: samples([4, 5, 122]),
        },
      ],
      isDark: false,
    })
    const series = option.series as LineSeriesOption[]

    expect(option.animation).toBe(false)
    expect(series.map(item => item.name)).toEqual(['Receive', 'Send'])
    expect(series[1].data).toEqual([
      [
        Date.UTC(2026, 11, 16),
        4,
      ],
      [Date.UTC(2026, 11, 16) + 1000, 5],
      [Date.UTC(2026, 11, 16) + 2000, 122],
    ])
    expect(option.yAxis).toMatchObject({ min: 0, max: 200, interval: 50 })
  })

  test('uses the fixed maximum and the unit formatter', () => {
    const yAxis = buildAreaOption({
      series: [
        {
          name: 'Total',
          data: samples([3]),
        },
      ],
      isDark: false,
      max: 100,
      yFormatter: value => `${value.toFixed(2)}%`,
    }).yAxis as Loose

    expect(yAxis).toMatchObject({ max: 100, interval: 25 })
    expect(yAxis.axisLabel.formatter(25)).toBe('25.00%')
  })

  test('accepts empty series and a single sample', () => {
    const empty = buildAreaOption({
      series: [
        { name: 'Total', data: [] },
      ],
      isDark: false,
    })
    expect(empty.yAxis).toMatchObject({ max: 4, interval: 1 })
    expect(empty.xAxis).toMatchObject({ min: 'dataMin', max: 'dataMax' })

    const time = Date.UTC(2026, 11, 16)
    const single = buildAreaOption({
      series: [
        {
          name: 'Total',
          data: samples([1], time),
        },
      ],
      isDark: false,
    })
    expect(single.xAxis).toMatchObject({ min: time - 1000, max: time + 1000 })
  })

  test('changes the text color with the theme', () => {
    const color = (isDark: boolean) => (buildAreaOption({ series: [], isDark }).xAxis as Loose).axisLabel.color
    expect(color(true)).toBe('#b4b4b4')
    expect(color(false)).not.toBe(color(true))
  })
})

describe('buildRadialOption', () => {
  const value = (percent?: number) => (buildRadialOption(percent).series as Loose)[0].data[0].value

  test('limits the value to the ring', () => {
    expect(value(44.5)).toBe(44.5)
    expect(value(120)).toBe(100)
    expect(value(-1)).toBe(0)
    expect(value(Number.NaN)).toBe(0)
    expect(value(undefined)).toBe(0)
  })

  test('paints the progress in the given color', () => {
    expect(withAlpha('#87d068', 0.85)).toBe('rgba(135, 208, 104, 0.85)')
    expect((buildRadialOption(1, '#87d068').series as Loose)[0].progress.itemStyle.color).toBe('rgba(135, 208, 104, 0.85)')
  })
})

describe('buildHourlyStats', () => {
  const start = new Date('2026-12-16T00:00:00').getTime() / 1000
  const item = (hour: number, pv: number): HourlyStats => ({
    hour: 0,
    uv: 1,
    pv,
    timestamp: start + hour * 3600,
  })

  test('fills the 24 local hours of the end date and drops other days', () => {
    const input = [
      item(23, 5),
      item(2, 3),
      item(-1, 9),
      item(24, 9),
    ]
    const stats = buildHourlyStats(input, '2026-12-16')

    expect(stats.map(entry => entry.hour)).toEqual(Array.from({ length: 24 }, (_, hour) => hour))
    expect(stats.map(entry => entry.pv).filter(Boolean)).toEqual([3, 5])
    expect(stats[2]).toMatchObject({ hour: 2, pv: 3 })
    expect(input[0].pv).toBe(5)
  })

  test('is all zeros without traffic', () => {
    expect(buildHourlyStats([], '2026-12-16').every(entry => entry.pv === 0 && entry.uv === 0)).toBe(true)
  })
})

describe('nginx log charts', () => {
  const daily = (count: number): DailyStats[] => Array.from({ length: count }, (_, index) => ({
    date: new Date(2026, 10, index + 1, 12).toISOString(),
    pv: 1000 + index,
    uv: index,
    timestamp: 0,
  }))

  test('draws PV before UV with localized counts', () => {
    for (const option of [
      buildHourlyOption(buildHourlyStats([], '2026-12-16'), labels, false),
      buildDailyOption(daily(3), labels, false),
    ] as Loose[]) {
      expect(option.series.map((item: Loose) => item.name)).toEqual(['PV', 'UV'])
      expect(option.yAxis.axisLabel.formatter(12345)).toBe((12345).toLocaleString())
      expect(option.tooltip.valueFormatter(12345)).toBe((12345).toLocaleString())
      expect(option).toMatchObject({
        title: { text: 'Title' },
        xAxis: { name: 'X' },
        yAxis: { name: 'Y' },
      })
    }
  })

  test('starts the bars at zero, while the lines may start above it', () => {
    expect((buildHourlyOption(buildHourlyStats([], '2026-12-16'), labels, false).yAxis as Loose).scale).toBeUndefined()
    expect((buildDailyOption(daily(3), labels, false).yAxis as Loose).scale).toBe(true)
  })

  test('thins out and rotates the dates of a long range', () => {
    expect([1, 10, 11, 20, 30].map(dailyLabelInterval)).toEqual([0, 0, 1, 1, 2])
    expect((buildDailyOption(daily(10), labels, false).xAxis as Loose).axisLabel.rotate).toBe(0)

    const long = buildDailyOption(daily(30), labels, false).xAxis as Loose
    expect(long.axisLabel).toMatchObject({ rotate: 45, interval: 2 })
    expect(long.data).toHaveLength(30)
    expect(long.data[0]).toBe('11-1')
  })

  test('shows the point of a single day', () => {
    const showSymbol = (count: number) => (buildDailyOption(daily(count), labels, false).series as Loose)[0].showSymbol
    expect(showSymbol(1)).toBe(true)
    expect(showSymbol(2)).toBe(false)
  })
})
