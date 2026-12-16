import type { EChartsOption } from 'echarts'
import type { DailyStats, HourlyStats } from '@/api/nginx_log'
import {
  chartAxisLine,
  chartAxisTick,
  chartSplitLine,
  chartTextColor,
  chartTextStyle,
  chartTooltipStyle,
  verticalGradient,
  withAlpha,
} from '@/components/Chart/options'

const HOUR = 60 * 60
const PV_COLOR = '#1890ff'
const UV_COLOR = '#52c41a'

interface ChartLabels {
  title: string
  xAxis: string
  yAxis: string
}

/** The 24 local hours of the end date, with zeros for the hours without traffic. */
export function buildHourlyStats(stats: HourlyStats[], endDate?: string): HourlyStats[] {
  const startOfDay = endDate
    ? new Date(`${endDate}T00:00:00`)
    : new Date()
  startOfDay.setHours(0, 0, 0, 0)
  const start = Math.floor(startOfDay.getTime() / 1000)
  const sorted = [...stats].sort((a, b) => a.timestamp - b.timestamp)

  return Array.from({ length: 24 }, (_, hour) => {
    const timestamp = start + hour * HOUR
    const found = sorted.find(item => item.timestamp >= timestamp && item.timestamp < timestamp + HOUR)
    return found
      ? { ...found, hour }
      : { hour, uv: 0, pv: 0, timestamp }
  })
}

/** Labels to skip between two shown dates, so that a long range stays readable. */
export function dailyLabelInterval(count: number) {
  if (count > 20)
    return Math.ceil(count / 10) - 1
  if (count > 10)
    return 1
  return 0
}

function formatCount(value: unknown) {
  return Number(value).toLocaleString()
}

function baseOption(labels: ChartLabels, isDark: boolean, icon: string): EChartsOption {
  const nameTextStyle = {
    ...chartTextStyle(isDark),
    fontWeight: 'bold' as const,
  }

  return {
    textStyle: chartTextStyle(isDark),
    color: [PV_COLOR, UV_COLOR],
    title: {
      text: labels.title,
      left: 'center',
      top: 3,
      padding: 0,
      textStyle: {
        ...nameTextStyle,
        fontSize: 14,
      },
    },
    legend: {
      top: 40,
      icon,
      itemWidth: 12,
      itemHeight: 12,
      itemGap: 12,
      inactiveColor: isDark
        ? '#555'
        : '#ccc',
      textStyle: chartTextStyle(isDark),
    },
    grid: {
      top: 75,
      right: 10,
      bottom: 16,
      left: 4,
      outerBoundsMode: 'same',
      outerBoundsContain: 'all',
    },
    yAxis: {
      type: 'value',
      name: labels.yAxis,
      nameLocation: 'middle',
      nameTextStyle: { ...nameTextStyle, fontSize: 11 },
      // Counts have no fractions.
      minInterval: 1,
      splitLine: chartSplitLine,
      axisLabel: {
        color: chartTextColor(isDark),
        fontSize: 11,
        formatter: formatCount,
      },
    },
    xAxis: {
      type: 'category',
      name: labels.xAxis,
      nameLocation: 'middle',
      nameTextStyle: { ...nameTextStyle, fontSize: 12 },
      axisLine: chartAxisLine,
      axisTick: chartAxisTick,
    },
  }
}

export function buildHourlyOption(stats: HourlyStats[], labels: ChartLabels, isDark: boolean): EChartsOption {
  const base = baseOption(labels, isDark, 'rect')

  return {
    ...base,
    tooltip: {
      ...chartTooltipStyle(isDark),
      trigger: 'item',
      valueFormatter: formatCount,
    },
    xAxis: {
      ...base.xAxis,
      data: stats.map(item => `${item.hour}`),
      axisLabel: {
        color: chartTextColor(isDark),
        fontSize: 12,
      },
    } as EChartsOption['xAxis'],
    series: [
      {
        name: 'PV',
        data: stats.map(item => item.pv),
      },
      {
        name: 'UV',
        data: stats.map(item => item.uv),
      },
    ].map(item => ({
      ...item,
      type: 'bar',
      barGap: '40%',
      barCategoryGap: '30%',
    })),
  }
}

export function buildDailyOption(stats: DailyStats[], labels: ChartLabels, isDark: boolean): EChartsOption {
  const base = baseOption(labels, isDark, 'circle')

  return {
    ...base,
    tooltip: {
      ...chartTooltipStyle(isDark),
      trigger: 'axis',
      valueFormatter: formatCount,
      axisPointer: {
        type: 'line',
        lineStyle: { color: '#b6b6b6', type: 'dashed' },
      },
    },
    // Lines show the trend, so the axis may start above zero. Bars must not.
    yAxis: {
      ...base.yAxis,
      scale: true,
    } as EChartsOption['yAxis'],
    xAxis: {
      ...base.xAxis,
      boundaryGap: false,
      data: stats.map(item => {
        const date = new Date(item.date)
        return `${date.getMonth() + 1}-${date.getDate()}`
      }),
      axisLabel: {
        color: chartTextColor(isDark),
        fontSize: 12,
        interval: dailyLabelInterval(stats.length),
        hideOverlap: true,
        rotate: stats.length > 10
          ? 45
          : 0,
      },
    } as EChartsOption['xAxis'],
    series: [
      {
        name: 'PV',
        data: stats.map(item => item.pv),
        color: PV_COLOR,
        fade: '#8cc8ff',
      },
      {
        name: 'UV',
        data: stats.map(item => item.uv),
        color: UV_COLOR,
        fade: '#a9e28d',
      },
    ].map(({ name, data, color, fade }) => ({
      type: 'line',
      name,
      data,
      smooth: 0.35,
      smoothMonotone: 'x',
      // Symbols appear on hover. A single day has no line to draw, so it needs its point.
      showSymbol: data.length === 1,
      symbol: 'circle',
      symbolSize: 10,
      lineStyle: { width: 2 },
      areaStyle: {
        opacity: 1,
        color: verticalGradient(withAlpha(color, 0.64), withAlpha(fade, 0.04)),
      },
    })),
  }
}
