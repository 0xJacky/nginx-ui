import type { AnalyticHistory, HistoryPoint, HistoryRange } from '@/api/analytic'
import type { SeriesPoint } from '@/components/Chart/types'

export type ChartRange = 'live' | HistoryRange

const rangeDays: Record<HistoryRange, number> = {
  '1h': 1 / 24,
  '12h': 0.5,
  '1d': 1,
  '7d': 7,
}

/** Ranges the recorded history can fill. Empty when no history is kept. */
export function availableRanges(historyDays = 0): HistoryRange[] {
  return (Object.keys(rangeDays) as HistoryRange[]).filter(range => rangeDays[range] <= historyDays)
}

type ValueKey = Exclude<keyof HistoryPoint, 'time'>

/** One line of a chart, with a gap wherever nothing was recorded. */
export function historySeries(history: AnalyticHistory, key: ValueKey): SeriesPoint[] {
  return history.points.map((point, index) => ({
    x: history.start + index * history.step,
    y: point?.[key] ?? null,
  }))
}
