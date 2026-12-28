import type { EChartsOption } from 'echarts'
import type { InspectPoint } from '@/api/inspect'
import { chartSplitLine, chartTextColor, chartTextStyle, chartTooltipStyle } from '@/components/Chart/options'
import { bytesToSize } from '@/lib/helper'

export type TimeChartKind = 'traffic' | 'latency' | 'findings' | 'bandwidth' | 'completed'

/**
 * Colors of the status classes, in stack order. The order and both steps are
 * checked for color-vision separation against the light and the dark card;
 * 5xx is magenta rather than red because red beside the 4xx yellow is too
 * close on the dark card.
 */
const STATUS_COLORS = {
  light: [
    '#257de0',
    '#00b894',
    '#f2a600',
    '#ee7fac',
  ],
  dark: [
    '#338ced',
    '#00a888',
    '#d28e05',
    '#e24d8b',
  ],
}
const LATENCY_COLORS = {
  light: ['#257de0', '#f47230'],
  dark: ['#338ced', '#e76624'],
}
const FINDING_COLOR = {
  light: '#ec4647',
  dark: '#eb6263',
}

function formatCount(value: unknown) {
  return Number(value).toLocaleString()
}

function formatMs(value: unknown) {
  const ms = Number(value)
  return ms >= 1000
    ? `${(ms / 1000).toFixed(2)} s`
    : `${Math.round(ms)} ms`
}

function base(isDark: boolean, legend: boolean): EChartsOption {
  return {
    textStyle: chartTextStyle(isDark),
    legend: legend
      ? {
          // One scrolling row: a wrapped legend would run into the plot,
          // which leaves room for a single line.
          type: 'scroll',
          top: 0,
          left: 0,
          right: 0,
          pageIconSize: 10,
          pageIconColor: isDark
            ? '#d9d9d9'
            : '#595959',
          pageIconInactiveColor: isDark
            ? '#474747'
            : '#c2c2c2',
          pageTextStyle: {
            color: chartTextColor(isDark),
          },
          icon: 'roundRect',
          itemWidth: 10,
          itemHeight: 10,
          textStyle: chartTextStyle(isDark),
        }
      : undefined,
    grid: {
      top: legend
        ? 32
        : 12,
      right: 12,
      bottom: 4,
      left: 4,
      outerBoundsMode: 'same',
      outerBoundsContain: 'all',
    },
    xAxis: {
      type: 'time',
      axisLine: {
        lineStyle: {
          color: isDark
            ? '#474747'
            : '#c2c2c2',
        },
      },
      axisLabel: {
        color: chartTextColor(isDark),
        fontSize: 11,
        hideOverlap: true,
      },
      splitLine: { show: false },
    },
  }
}

function valueAxis(isDark: boolean, formatter: (v: unknown) => string): EChartsOption['yAxis'] {
  return {
    type: 'value',
    minInterval: 1,
    splitLine: {
      ...chartSplitLine,
      lineStyle: {
        color: isDark
          ? '#303030'
          : '#e7e7e7',
      },
    },
    axisLabel: {
      color: chartTextColor(isDark),
      fontSize: 11,
      formatter,
    },
  }
}

/** The options of one chart over the points of /inspect/timeseries. */
export function buildTimeOption(kind: TimeChartKind, points: InspectPoint[], isDark: boolean, labels: Record<string, string>): EChartsOption {
  const mode = isDark
    ? 'dark'
    : 'light'
  const at = (p: InspectPoint) => p.time * 1000
  // Each bar ends in a 2px surface gap, so neighbouring fills stay apart.
  const surface = isDark
    ? '#141414'
    : '#ffffff'

  if (kind === 'traffic') {
    const keys = [
      'status_2xx',
      'status_3xx',
      'status_4xx',
      'status_5xx',
    ] as const
    return {
      ...base(isDark, true),
      color: STATUS_COLORS[mode],
      tooltip: {
        ...chartTooltipStyle(isDark),
        trigger: 'axis',
        valueFormatter: formatCount,
      },
      yAxis: valueAxis(isDark, formatCount),
      series: keys.map((key, i) => ({
        type: 'bar',
        id: key,
        name: labels[key],
        stack: 'status',
        barMaxWidth: 18,
        itemStyle: {
          borderColor: surface,
          borderWidth: 1,
          borderRadius: i === keys.length - 1
            ? [3, 3, 0, 0]
            : 0,
        },
        emphasis: { focus: 'series' },
        data: points.map(p => [
          at(p),
          p[key],
        ]),
      })),
    }
  }

  if (kind === 'latency') {
    return {
      ...base(isDark, true),
      color: LATENCY_COLORS[mode],
      tooltip: {
        ...chartTooltipStyle(isDark),
        trigger: 'axis',
        valueFormatter: formatMs,
      },
      yAxis: {
        ...valueAxis(isDark, formatMs) as object,
        minInterval: 0,
      },
      series: (['avg_ms', 'p95_ms'] as const).map(key => ({
        type: 'line',
        id: key,
        name: labels[key],
        triggerLineEvent: true,
        showSymbol: points.length === 1,
        symbolSize: 8,
        lineStyle: { width: 2 },
        data: points.map(p => [
          at(p),
          Math.round(p[key]),
        ]),
      })),
    }
  }

  if (kind === 'completed') {
    // The whole size of the requests that ended in each bucket, sent and
    // received side by side.
    return {
      ...base(isDark, true),
      color: LATENCY_COLORS[mode],
      tooltip: {
        ...chartTooltipStyle(isDark),
        trigger: 'axis',
        valueFormatter: formatBytes,
      },
      yAxis: {
        ...valueAxis(isDark, formatBytes) as object,
        minInterval: 0,
      },
      series: (['completed_sent', 'completed_received'] as const).map(key => ({
        type: 'bar',
        id: key,
        name: labels[key],
        barMaxWidth: 12,
        barGap: '10%',
        itemStyle: {
          borderRadius: [3, 3, 0, 0],
        },
        emphasis: { focus: 'series' },
        data: points.map(p => [
          at(p),
          p[key] ?? 0,
        ]),
      })),
    }
  }

  if (kind === 'bandwidth') {
    return {
      ...base(isDark, true),
      color: LATENCY_COLORS[mode],
      tooltip: {
        ...chartTooltipStyle(isDark),
        trigger: 'axis',
        valueFormatter: formatBytes,
      },
      yAxis: {
        ...valueAxis(isDark, formatBytes) as object,
        minInterval: 0,
      },
      series: (['bytes_sent', 'bytes_received'] as const).map(key => ({
        type: 'line',
        id: key,
        name: labels[key],
        triggerLineEvent: true,
        showSymbol: points.length === 1,
        symbolSize: 8,
        lineStyle: { width: 2 },
        data: points.map(p => [
          at(p),
          p[key] ?? 0,
        ]),
      })),
    }
  }

  return {
    ...base(isDark, false),
    color: [FINDING_COLOR[mode]],
    tooltip: {
      ...chartTooltipStyle(isDark),
      trigger: 'axis',
      valueFormatter: formatCount,
    },
    yAxis: valueAxis(isDark, formatCount),
    series: [
      {
        type: 'bar',
        id: 'findings',
        name: labels.findings,
        barMaxWidth: 18,
        itemStyle: {
          borderRadius: [3, 3, 0, 0],
        },
        data: points.map(p => [
          at(p),
          p.findings,
        ]),
      },
    ],
  }
}

/**
 * The categorical slots, in their fixed order. Both steps are checked for
 * color-vision separation against the light and the dark card. A value
 * keeps its slot by its rank in the result, and "Other" is neutral.
 */
export const CATEGORICAL = {
  light: [
    '#257de0',
    '#f47230',
    '#00b894',
    '#f2a600',
    '#ee7fac',
    '#008a17',
    '#6a4ce2',
    '#ec4647',
  ],
  dark: [
    '#338ced',
    '#e76624',
    '#00a888',
    '#d28e05',
    '#e24d8b',
    '#0aac23',
    '#9887ef',
    '#eb6263',
  ],
}
const OTHER_COLOR = {
  light: '#b4b4b4',
  dark: '#5c5c5c',
}

export function formatBytes(value: unknown) {
  return bytesToSize(Number(value))
}

/** One series of a split chart, such as the requests of one site. */
export interface SplitSeries {
  key: string
  label: string
  other?: boolean
}

/**
 * Stacked bars of the top values of a dimension over time, from
 * /inspect/series. Each series id is its key, so a click can drill into it.
 */
export function buildSeriesOption(series: SplitSeries[], points: { time: number, values: number[] }[], isDark: boolean, bytes: boolean): EChartsOption {
  const mode = isDark
    ? 'dark'
    : 'light'
  const format = bytes
    ? formatBytes
    : formatCount
  return {
    ...base(isDark, true),
    color: series.map((s, i) => s.other
      ? OTHER_COLOR[mode]
      : CATEGORICAL[mode][i % CATEGORICAL[mode].length]),
    tooltip: {
      ...chartTooltipStyle(isDark),
      trigger: 'axis',
      valueFormatter: format,
    },
    yAxis: {
      ...valueAxis(isDark, format) as object,
      minInterval: bytes
        ? 0
        : 1,
    },
    series: series.map((s, i) => ({
      type: 'bar',
      id: s.key,
      name: s.label,
      stack: 'total',
      barMaxWidth: 18,
      emphasis: { focus: 'series' },
      itemStyle: {
        borderColor: isDark
          ? '#141414'
          : '#ffffff',
        borderWidth: 1,
      },
      data: points.map(p => [
        p.time * 1000,
        p.values[i] ?? 0,
      ]),
    })),
  }
}

/** One slice of a pie. */
export interface PieSlice {
  key: string
  label: string
  value: number
  other?: boolean
  /** A fixed color, such as the one of a status class. */
  color?: string
}

/**
 * The color of each slice, in order: its fixed color, gray for the rest, or
 * the next categorical slot. The chart and its legend share them.
 */
export function pieColors(slices: PieSlice[], isDark: boolean): string[] {
  const mode = isDark
    ? 'dark'
    : 'light'
  let slot = 0
  return slices.map(s => s.color ?? (s.other
    ? OTHER_COLOR[mode]
    : CATEGORICAL[mode][slot++ % CATEGORICAL[mode].length]))
}

/**
 * A donut of shares; each slice id is its key, to drill in. The legend is
 * drawn beside it in HTML, so long names never cover the ring.
 */
export function buildPieOption(slices: PieSlice[], isDark: boolean, bytes: boolean): EChartsOption {
  const format = bytes
    ? formatBytes
    : formatCount
  const colors = pieColors(slices, isDark)
  return {
    textStyle: chartTextStyle(isDark),
    tooltip: {
      ...chartTooltipStyle(isDark),
      trigger: 'item',
      valueFormatter: format,
      confine: true,
    },
    series: [
      {
        type: 'pie',
        radius: ['55%', '90%'],
        center: ['50%', '50%'],
        avoidLabelOverlap: true,
        label: { show: false },
        itemStyle: {
          borderColor: isDark
            ? '#141414'
            : '#ffffff',
          borderWidth: 2,
        },
        data: slices.map((s, i) => ({
          id: s.key,
          name: s.label,
          value: s.value,
          itemStyle: {
            color: colors[i],
          },
        })),
      },
    ],
  }
}

/** The colors of the status classes 2xx to 5xx, for a pie of them. */
export function statusClassColors(isDark: boolean): string[] {
  return STATUS_COLORS[isDark
    ? 'dark'
    : 'light']
}
