import type { LocationQuery, LocationQueryRaw } from 'vue-router'
import type { FilterField } from '../labels'
import type { InspectDimension, InspectFilter, InspectKind, Severity } from '@/api/inspect'

/** Time range presets, in minutes. */
export const RANGE_PRESETS = {
  '15m': 15,
  '1h': 60,
  '6h': 6 * 60,
  '24h': 24 * 60,
  '3d': 3 * 24 * 60,
  '7d': 7 * 24 * 60,
  '30d': 30 * 24 * 60,
} as const

export type RangePreset = keyof typeof RANGE_PRESETS

export const DEFAULT_RANGE: RangePreset = '1h'

/** Query keys that hold a filter field. The range is kept apart. */
const FIELD_KEYS: (keyof InspectFilter)[] = [
  'kind',
  'host',
  'client',
  'country',
  'method',
  'path',
  'path_like',
  'status',
  'upstream',
  'sni',
  'tls_protocol',
  'user_agent',
  'server_port',
  'rule',
  'category',
  'min_severity',
  'flagged',
  'min_duration_ms',
  'min_bytes_received',
  'where',
]

function first(value: LocationQuery[string]): string | undefined {
  const v = Array.isArray(value)
    ? value[0]
    : value
  return v ?? undefined
}

/** Reads the filter fields of a route query. */
export function fieldsFromQuery(query: LocationQuery): InspectFilter {
  const filter: InspectFilter = {}
  for (const key of FIELD_KEYS) {
    const raw = first(query[key])
    if (raw === undefined || raw === '')
      continue
    switch (key) {
      case 'server_port':
      case 'min_duration_ms':
      case 'min_bytes_received': {
        const n = Number(raw)
        if (Number.isFinite(n) && n > 0)
          filter[key] = n
        break
      }
      case 'flagged':
        if (raw === 'true' || raw === '1')
          filter.flagged = true
        break
      case 'kind':
        if (raw === 'http' || raw === 'stream')
          filter.kind = raw as InspectKind
        break
      case 'min_severity':
        filter.min_severity = raw as Severity
        break
      default:
        (filter as Record<string, unknown>)[key] = raw
    }
  }
  return filter
}

/** A fixed time window, in Unix seconds. */
export interface TimeWindow {
  from: number
  to: number
}

/** Reads the fixed window of a route query, which wins over the range. */
export function windowFromQuery(query: LocationQuery): TimeWindow | null {
  const from = Number(first(query.from))
  const to = Number(first(query.to))
  return Number.isFinite(from) && Number.isFinite(to) && from > 0 && to > from
    ? { from, to }
    : null
}

export function rangeFromQuery(query: LocationQuery): RangePreset {
  const raw = first(query.range)
  return raw && raw in RANGE_PRESETS
    ? raw as RangePreset
    : DEFAULT_RANGE
}

/** The filter field a dimension of /inspect/top drills into. */
export function fieldOfDimension(dimension: InspectDimension): FilterField {
  return dimension
}

/**
 * The filter of the inspection pages, kept in the route query so that every
 * drill-down can be shared, bookmarked and undone with the back button. The
 * range is a preset relative to `now`, which refresh() moves forward.
 */
export function useInspectFilter() {
  const route = useRoute()
  const router = useRouter()
  const now = ref(Date.now())

  const range = computed(() => rangeFromQuery(route.query))
  const timeWindow = computed(() => windowFromQuery(route.query))
  const fields = computed(() => fieldsFromQuery(route.query))

  const filter = computed<InspectFilter>(() => {
    if (timeWindow.value) {
      return {
        ...fields.value,
        ...timeWindow.value,
      }
    }
    const to = Math.floor(now.value / 1000)
    return {
      ...fields.value,
      from: to - RANGE_PRESETS[range.value] * 60,
      to,
    }
  })

  /** The fields that narrow the selection, for the chips of the filter bar. */
  const active = computed(() => Object.entries(fields.value)
    .filter(([, value]) => value !== undefined && value !== '' && value !== false)
    .map(([key, value]) => ({
      key: key as keyof InspectFilter,
      value: String(value),
    })))

  function replaceQuery(query: LocationQueryRaw) {
    router.replace({ query })
  }

  function pushQuery(query: LocationQueryRaw) {
    router.push({ query })
  }

  function setRange(value: RangePreset) {
    now.value = Date.now()
    replaceQuery({
      ...route.query,
      from: undefined,
      to: undefined,
      range: value === DEFAULT_RANGE
        ? undefined
        : value,
    })
  }

  /** Narrows to a fixed window, such as the bucket of a clicked bar. */
  function setWindow(value: TimeWindow | null) {
    pushQuery({
      ...route.query,
      from: value?.from,
      to: value?.to,
    })
  }

  /** Sets or, with an empty value, clears one field. */
  function setField(key: keyof InspectFilter, value: string | number | boolean | undefined) {
    const query: LocationQueryRaw = { ...route.query }
    if (value === undefined || value === '' || value === false)
      delete query[key]
    else
      query[key] = String(value)
    pushQuery(query)
  }

  /** Narrows the selection to one value of a dimension. */
  function drill(dimension: InspectDimension, value: string) {
    setField(fieldOfDimension(dimension), value)
  }

  /** Clears every field and keeps the range. */
  function reset() {
    pushQuery({ range: route.query.range })
  }

  function refresh() {
    now.value = Date.now()
  }

  /** The query of the current selection, to open another page with it. */
  const query = computed<LocationQueryRaw>(() => ({ ...route.query }))

  return {
    filter,
    fields,
    range,
    timeWindow,
    setWindow,
    active,
    setRange,
    setField,
    drill,
    reset,
    refresh,
    query,
  }
}

/**
 * The route query that opens the requests behind a bucket of the data chart.
 * A long download counts its bytes in every bucket it ran in, but nginx logs
 * it when it ends, so this lists the requests that ended from the bucket to
 * the end of the window, the largest first. In the completed mode a bucket
 * holds the requests that ended in it, so it opens just those.
 */
export function transfersQuery(query: LocationQueryRaw, window: { to?: number }, time: number, bucket: number, series: string, mode: 'transferring' | 'completed' = 'transferring'): LocationQueryRaw {
  const from = Math.floor(time / 1000 / bucket) * bucket
  return {
    ...query,
    from,
    to: mode === 'completed'
      ? from + bucket
      : Math.max(window.to ?? Math.floor(Date.now() / 1000), from + bucket),
    sort: series.endsWith('received')
      ? 'received'
      : 'bytes',
    order: 'desc',
  }
}
