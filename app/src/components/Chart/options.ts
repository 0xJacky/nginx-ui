import type { EChartsOption } from 'echarts'
import type { Series } from './types'

const FONT_FAMILY = 'Helvetica, Arial, sans-serif'
const LINE_COLOR = '#e0e0e0'
const AREA_COLORS: [string, string][] = [
  ['#ff6385', '#ffb1c2'],
  ['#36a3eb', '#9bd1f5'],
]
const DAY = 24 * 60 * 60 * 1000

export function chartTextColor(isDark: boolean) {
  return isDark
    ? '#b4b4b4'
    : '#373d3f'
}

/** Text defaults shared by the charts. */
export function chartTextStyle(isDark: boolean) {
  return {
    color: chartTextColor(isDark),
    fontFamily: FONT_FAMILY,
  }
}

export function chartTooltipStyle(isDark: boolean) {
  return {
    confine: true,
    backgroundColor: isDark
      ? 'rgba(50, 50, 50, 0.9)'
      : 'rgba(255, 255, 255, 0.95)',
    borderColor: isDark
      ? '#555'
      : '#ccc',
    textStyle: {
      color: isDark
        ? '#e0e0e0'
        : '#333',
      fontFamily: FONT_FAMILY,
    },
  }
}

export const chartAxisLine = {
  show: true,
  lineStyle: { color: LINE_COLOR },
}

export const chartAxisTick = {
  show: true,
  lineStyle: { color: LINE_COLOR },
}

export const chartSplitLine = {
  show: true,
  lineStyle: { color: LINE_COLOR },
}

export function verticalGradient(from: string, to: string) {
  return {
    type: 'linear' as const,
    x: 0,
    y: 0,
    x2: 0,
    y2: 1,
    colorStops: [
      { offset: 0, color: from },
      { offset: 1, color: to },
    ],
  }
}

/** Adds an alpha channel to a #rrggbb color. */
export function withAlpha(hex: string, alpha: number) {
  const channels = [1, 3, 5].map(start => Number.parseInt(hex.slice(start, start + 2), 16))
  return `rgba(${channels.join(', ')}, ${alpha})`
}

/**
 * Upper bound of a value axis that starts at zero and has four equal steps.
 * A step is never below one, so an idle chart does not get fractions of a byte.
 */
export function niceAxisMax(dataMax: number) {
  if (!Number.isFinite(dataMax) || dataMax <= 4)
    return 4

  const step = dataMax / 4
  const magnitude = 10 ** Math.floor(Math.log10(step))
  const factor = [1, 2, 2.5, 5, 10].find(item => item * magnitude >= step) ?? 10
  return factor * magnitude * 4
}

/** Formats an axis time in the browser's time zone, with the day once the axis covers more than one. */
export function formatAxisTime(value: number, span: number) {
  const date = new Date(value)
  const pad = (part: number) => `${part}`.padStart(2, '0')
  const time = `${pad(date.getHours())}:${pad(date.getMinutes())}`
  return span > DAY
    ? `${date.getMonth() + 1}-${date.getDate()} ${time}`
    : `${time}:${pad(date.getSeconds())}`
}

export interface AreaOptionInput {
  series: Series[]
  isDark: boolean
  max?: number
  yFormatter?: (value: number) => string
}

/** Live area chart of the server dashboard. It redraws every second, so nothing is animated. */
export function buildAreaOption({ series, isDark, max, yFormatter }: AreaOptionInput): EChartsOption {
  const data = series.map(item => item.data.map(({ x, y }): [number, number | null] => [
    new Date(x).getTime(),
    y,
  ]))

  let first = Infinity
  let last = -Infinity
  let dataMax = 0
  for (const [x, y] of data.flat()) {
    first = Math.min(first, x)
    last = Math.max(last, x)
    if (y !== null && y > dataMax)
      dataMax = y
  }
  // A single sample has no extent, which ECharts would widen to two days.
  const isSingleTime = first === last
  const isEmpty = first > last
  const axisMax = max ?? niceAxisMax(dataMax)

  return {
    animation: false,
    textStyle: chartTextStyle(isDark),
    color: AREA_COLORS.map(([color]) => color),
    grid: {
      top: 30,
      right: 12,
      bottom: 46,
      left: 17,
      outerBoundsMode: 'same',
      outerBoundsContain: 'axisLabel',
    },
    legend: {
      bottom: 16,
      icon: 'circle',
      itemWidth: 12,
      itemHeight: 12,
      itemGap: 12,
      selectedMode: false,
      textStyle: chartTextStyle(isDark),
    },
    xAxis: {
      type: 'time',
      min: isSingleTime
        ? first - 1000
        : isEmpty ? 'dataMin' : first,
      max: isSingleTime
        ? last + 1000
        : isEmpty ? 'dataMax' : last,
      splitNumber: 3,
      axisLine: chartAxisLine,
      axisTick: chartAxisTick,
      splitLine: { show: false },
      axisLabel: {
        color: chartTextColor(isDark),
        fontSize: 12,
        hideOverlap: true,
        formatter: (value: number) => formatAxisTime(value, last - first),
      },
    },
    yAxis: {
      type: 'value',
      min: 0,
      max: axisMax,
      interval: axisMax / 4,
      splitLine: chartSplitLine,
      axisLabel: {
        color: chartTextColor(isDark),
        fontSize: 11,
        formatter: (value: number) => yFormatter?.(value) ?? `${Number(value.toFixed(2))}`,
      },
    },
    series: series.map((item, index) => {
      const [color, fade] = AREA_COLORS[index % AREA_COLORS.length]
      return {
        type: 'line',
        name: item.name,
        data: data[index],
        silent: true,
        showSymbol: false,
        smooth: 0.35,
        smoothMonotone: 'x',
        legendHoverLink: false,
        emphasis: { disabled: true },
        lineStyle: { width: 0 },
        areaStyle: {
          opacity: 1,
          color: verticalGradient(withAlpha(color, 0.42), withAlpha(fade, 0.25)),
        },
      }
    }),
  }
}

/** Ring of a usage gauge. Its labels are plain HTML on top of the canvas. */
export function buildRadialOption(percent: number | undefined, color = '#36a3eb'): EChartsOption {
  const value = Number.isFinite(percent)
    ? Math.min(Math.max(percent!, 0), 100)
    : 0

  return {
    series: [
      {
        type: 'gauge',
        radius: '100%',
        center: ['50%', '50%'],
        startAngle: 225,
        endAngle: -45,
        silent: true,
        animationDuration: 800,
        animationDurationUpdate: 350,
        pointer: { show: false },
        anchor: { show: false },
        axisTick: { show: false },
        splitLine: { show: false },
        axisLabel: { show: false },
        title: { show: false },
        detail: { show: false },
        axisLine: {
          lineStyle: {
            width: 18,
            color: [
              [1, 'rgba(242, 242, 242, 0.85)'],
            ],
          },
        },
        progress: {
          show: true,
          width: 18,
          itemStyle: {
            color: withAlpha(color, 0.85),
          },
        },
        data: [
          { value },
        ],
      },
    ],
  }
}
