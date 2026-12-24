import type { EChartsOption } from 'echarts'
import type { InspectPoint } from '@/api/inspect'
import { chartSplitLine, chartTextColor, chartTextStyle, chartTooltipStyle } from '@/components/Chart/options'

export type TimeChartKind = 'traffic' | 'latency' | 'findings'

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
          top: 0,
          left: 0,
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
