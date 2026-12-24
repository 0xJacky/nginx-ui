import { useStorage } from '@vueuse/core'
import dayjs from 'dayjs'
import relativeTime from 'dayjs/plugin/relativeTime'
import utc from 'dayjs/plugin/utc'

dayjs.extend(relativeTime)
dayjs.extend(utc)

/** How the inspection pages show a point in time. */
export type TimeFormat = 'time' | 'datetime' | 'datetime12' | 'relative' | 'utc'

const PATTERNS: Record<Exclude<TimeFormat, 'relative'>, string> = {
  time: 'HH:mm:ss',
  datetime: 'YYYY-MM-DD HH:mm:ss',
  datetime12: 'YYYY-MM-DD hh:mm:ss A',
  utc: 'YYYY-MM-DD HH:mm:ss [UTC]',
}

/** The full local time, for tooltips, whatever the chosen format. */
export const FULL_TIME = 'YYYY-MM-DD HH:mm:ss.SSS'

/** Formats a time, in Unix milliseconds or as a date string, in a format. */
export function formatTimeAs(value: number | string | undefined, format: TimeFormat): string {
  if (value === undefined || value === '' || value === 0)
    return ''
  const time = dayjs(value)
  if (!time.isValid())
    return ''
  if (format === 'relative')
    return time.fromNow()
  if (format === 'utc')
    return time.utc().format(PATTERNS.utc)
  return time.format(PATTERNS[format])
}

// One setting for every page and table, kept in the browser.
const timeFormat = useStorage<TimeFormat>('inspect_time_format', 'time')

export function useTimeFormat() {
  const options = computed(() => [
    {
      value: 'time',
      label: $gettext('Time (14:05:09)'),
    },
    {
      value: 'datetime',
      label: $gettext('Date and time (2026-01-31 14:05:09)'),
    },
    {
      value: 'datetime12',
      label: $gettext('12-hour (2026-01-31 02:05:09 PM)'),
    },
    {
      value: 'relative',
      label: $gettext('Relative (5 minutes ago)'),
    },
    {
      value: 'utc',
      label: $gettext('UTC (2026-01-31 13:05:09 UTC)'),
    },
  ])

  function formatTime(value: number | string | undefined): string {
    return formatTimeAs(value, timeFormat.value)
  }

  function fullTime(value: number | string | undefined): string {
    if (value === undefined || value === '' || value === 0)
      return ''
    return dayjs(value).format(FULL_TIME)
  }

  return {
    timeFormat,
    options,
    formatTime,
    fullTime,
  }
}
