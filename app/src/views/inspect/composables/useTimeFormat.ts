import { useStorage } from '@vueuse/core'
import dayjs from 'dayjs'
import relativeTime from 'dayjs/plugin/relativeTime'
import utc from 'dayjs/plugin/utc'

dayjs.extend(relativeTime)
dayjs.extend(utc)

/** How the inspection pages show a point in time. */
export type TimeFormat = 'time' | 'datetime' | 'datetime12' | 'relative' | 'utc'

/** How the formats with a date write it. */
export type DateFormat = 'iso' | 'us' | 'eu' | 'dotted' | 'medium' | 'us_medium'

const DATE_PATTERNS: Record<DateFormat, string> = {
  iso: 'YYYY-MM-DD',
  us: 'MM/DD/YYYY',
  eu: 'DD/MM/YYYY',
  dotted: 'DD.MM.YYYY',
  medium: 'D MMM YYYY',
  us_medium: 'MMM D, YYYY',
}

/** The full local time, for tooltips, whatever the chosen format. */
export const FULL_TIME = 'YYYY-MM-DD HH:mm:ss.SSS'

function pattern(format: Exclude<TimeFormat, 'relative'>, date: DateFormat): string {
  const day = DATE_PATTERNS[date] ?? DATE_PATTERNS.iso
  switch (format) {
    case 'time':
      return 'HH:mm:ss'
    case 'datetime12':
      return `${day} hh:mm:ss A`
    case 'utc':
      return `${day} HH:mm:ss [UTC]`
    default:
      return `${day} HH:mm:ss`
  }
}

/**
 * Formats a time, in Unix milliseconds or as a date string, in a format,
 * writing any date in a date format.
 */
export function formatTimeAs(value: number | string | undefined, format: TimeFormat, date: DateFormat = 'iso'): string {
  if (value === undefined || value === '' || value === 0)
    return ''
  const time = dayjs(value)
  if (!time.isValid())
    return ''
  if (format === 'relative')
    return time.fromNow()
  if (format === 'utc')
    return time.utc().format(pattern(format, date))
  return time.format(pattern(format, date))
}

/** A time alone only tells today: another day, such as the end of a block, needs its date. */
export function formatFor(value: number | string | undefined, format: TimeFormat, now: number = Date.now()): TimeFormat {
  return format === 'time' && value && !dayjs(value).isSame(now, 'day')
    ? 'datetime'
    : format
}

// One setting for every page and table, kept in the browser.
const timeFormat = useStorage<TimeFormat>('inspect_time_format', 'time')
const dateFormat = useStorage<DateFormat>('inspect_date_format', 'iso')

// The example every option shows: 31 January 2026, 14:05:09 local time.
const EXAMPLE = new Date(2026, 0, 31, 14, 5, 9).getTime()

export function useTimeFormat() {
  const options = computed(() => [
    {
      value: 'time',
      label: $gettext('Time (%{example})', {
        example: formatTimeAs(EXAMPLE, 'time'),
      }),
    },
    {
      value: 'datetime',
      label: $gettext('Date and time (%{example})', {
        example: formatTimeAs(EXAMPLE, 'datetime', dateFormat.value),
      }),
    },
    {
      value: 'datetime12',
      label: $gettext('12-hour (%{example})', {
        example: formatTimeAs(EXAMPLE, 'datetime12', dateFormat.value),
      }),
    },
    {
      value: 'relative',
      label: $gettext('Relative (5 minutes ago)'),
    },
    {
      value: 'utc',
      label: $gettext('UTC (%{example})', {
        example: formatTimeAs(EXAMPLE, 'utc', dateFormat.value),
      }),
    },
  ])

  const dateOptions = computed(() => (Object.keys(DATE_PATTERNS) as DateFormat[]).map(value => ({
    value,
    label: dayjs(EXAMPLE).format(DATE_PATTERNS[value]),
  })))

  function formatTime(value: number | string | undefined): string {
    return formatTimeAs(value, formatFor(value, timeFormat.value), dateFormat.value)
  }

  function fullTime(value: number | string | undefined): string {
    if (value === undefined || value === '' || value === 0)
      return ''
    return dayjs(value).format(FULL_TIME)
  }

  return {
    timeFormat,
    dateFormat,
    options,
    dateOptions,
    formatTime,
    fullTime,
  }
}
