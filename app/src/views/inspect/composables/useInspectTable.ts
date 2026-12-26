import type { TableSortOrder as SortOrder } from 'antdv-next'
import type { MaybeRefOrGetter } from 'vue'
import { useStorage } from '@vueuse/core'
// The thicker horizontal scroll bar of the tables that use inspectTableClass.
import '../inspectTable.css'

/** The class that gives an inspection table its thicker scroll bar. */
export const inspectTableClass = 'inspect-table'

/** A column of an inspection table. */
export interface InspectColumn<Row = unknown> {
  key: string
  title: string
  width: number
  minWidth?: number
  ellipsis?: boolean
  align?: 'left' | 'right' | 'center'
  /** Starts hidden; the person can show it. */
  hidden?: boolean
  /** Keeps the column at an edge of the table while it scrolls. */
  pin?: 'left' | 'right'
  /** Can not be hidden, such as the actions. */
  fixed?: boolean
  /** Sorts the loaded rows. A table sorted by the server leaves this out. */
  compare?: (a: Row, b: Row) => number
  /** The table can be sorted by this column. */
  sortable?: boolean
}

/** The layout a person chose for a table, kept in the browser. */
interface TableLayout {
  order: string[]
  hidden: string[]
  shown: string[]
  widths: Record<string, number>
}

export interface ColumnChoice {
  key: string
  title: string
  visible: boolean
  fixed: boolean
}

export interface TableSort {
  key: string
  desc: boolean
}

/**
 * The columns of an inspection table, which a person can resize, hide, show
 * and reorder. The layout is kept per table in the browser. sort, when given,
 * is the column the rows are sorted by; the table shows it.
 */
export function useInspectTable<Row>(id: string, defs: MaybeRefOrGetter<InspectColumn<Row>[]>, sort?: MaybeRefOrGetter<TableSort | null>) {
  const layout = useStorage<TableLayout>(`inspect_table_${id}`, {
    order: [],
    hidden: [],
    shown: [],
    widths: {},
  }, undefined, { mergeDefaults: true })

  const all = computed(() => toValue(defs))

  const ordered = computed(() => {
    const byKey = new Map(all.value.map(c => [c.key, c]))
    const keys = layout.value.order.filter(k => byKey.has(k))
    // A column added since the layout was saved goes after the one it
    // follows in the definition, or first.
    all.value.forEach((c, i) => {
      if (keys.includes(c.key))
        return
      const after = i > 0
        ? keys.indexOf(all.value[i - 1].key)
        : -1
      keys.splice(after + 1, 0, c.key)
    })
    return keys.map(k => byKey.get(k)!)
  })

  function isVisible(c: InspectColumn<Row>) {
    if (c.fixed)
      return true
    if (c.hidden)
      return layout.value.shown.includes(c.key)
    return !layout.value.hidden.includes(c.key)
  }

  function orderOf(key: string): SortOrder | null {
    const s = toValue(sort)
    if (!s || s.key !== key)
      return null
    return s.desc
      ? 'descend'
      : 'ascend'
  }

  /** The columns to pass to ATable. */
  const columns = computed(() => ordered.value.filter(isVisible).map(c => ({
    key: c.key,
    title: c.title,
    width: layout.value.widths[c.key] ?? c.width,
    minWidth: c.minWidth ?? 60,
    ellipsis: c.ellipsis,
    align: c.align,
    fixed: c.pin,
    resizable: true,
    sorter: c.compare ?? (c.sortable || undefined),
    sortOrder: sort === undefined
      ? undefined
      : orderOf(c.key),
    sortDirections: [
      'descend',
      'ascend',
    ] as SortOrder[],
    showSorterTooltip: false,
  })))

  /** The width the table needs, for its horizontal scroll. */
  const scrollX = computed(() => columns.value.reduce((sum, c) => sum + c.width, 0))

  const choices = computed<ColumnChoice[]>(() => ordered.value.map(c => ({
    key: c.key,
    title: c.title,
    visible: isVisible(c),
    fixed: !!c.fixed,
  })))

  function onResize(width: number, _column: unknown, key: string | number) {
    layout.value.widths = {
      ...layout.value.widths,
      [String(key)]: Math.round(width),
    }
  }

  function setVisible(key: string, visible: boolean) {
    const def = all.value.find(c => c.key === key)
    if (!def || def.fixed)
      return
    const { hidden, shown } = layout.value
    layout.value.hidden = hidden.filter(k => k !== key)
    layout.value.shown = shown.filter(k => k !== key)
    if (def.hidden && visible)
      layout.value.shown.push(key)
    if (!def.hidden && !visible)
      layout.value.hidden.push(key)
  }

  /** Moves a column one place left (-1) or right (1). */
  function move(key: string, step: -1 | 1) {
    const keys = ordered.value.map(c => c.key)
    const from = keys.indexOf(key)
    const to = from + step
    if (from < 0 || to < 0 || to >= keys.length)
      return
    keys.splice(to, 0, ...keys.splice(from, 1))
    layout.value.order = keys
  }

  function reset() {
    layout.value = {
      order: [],
      hidden: [],
      shown: [],
      widths: {},
    }
  }

  return {
    columns,
    scrollX,
    choices,
    onResize,
    setVisible,
    move,
    reset,
  }
}
