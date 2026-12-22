import { describe, expect, test } from 'bun:test'
import { buildAreaOption } from '@/components/Chart/options'
import { availableRanges, historySeries } from '@/views/dashboard/analyticHistory'

const point = {
  time: 60,
  cpu_user: 1,
  cpu_total: 0,
  net_recv: 5,
  net_sent: 6,
  disk_reads: 7,
  disk_writes: 8,
}

describe('analytic history', () => {
  test('only offers ranges the retention covers', () => {
    expect(availableRanges()).toEqual([])
    expect(availableRanges(0)).toEqual([])
    expect(availableRanges(1)).toEqual(['1h', '12h', '1d'])
    expect(availableRanges(7)).toEqual(['1h', '12h', '1d', '7d'])
  })

  test('keeps zero values apart from gaps', () => {
    const history = {
      start: 60_000,
      step: 60_000,
      points: [point, null, point],
    }
    expect(historySeries(history, 'cpu_total')).toEqual([
      { x: 60_000, y: 0 },
      { x: 120_000, y: null },
      { x: 180_000, y: 0 },
    ])
  })

  test('the axis covers the whole range, not only the recorded part', () => {
    const data = historySeries({
      start: 1000,
      step: 1000,
      points: [null, null, point],
    }, 'net_recv')
    const option = buildAreaOption({
      series: [
        { name: 'Receive', data },
      ],
      isDark: false,
    })
    expect(option.xAxis).toMatchObject({ min: 1000, max: 3000 })
    expect(option.yAxis).toMatchObject({ max: 8 })
  })
})
