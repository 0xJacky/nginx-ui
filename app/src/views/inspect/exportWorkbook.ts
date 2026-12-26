import type { InspectExportDocument } from '@/api/inspect'

/** A column of the records sheet. */
export interface SheetColumn {
  key: string
  header: string
  width: number
}

const MIN_WIDTH = 8
const MAX_WIDTH = 60

/** Record keys whose values are Unix milliseconds, shown as times. */
const TIME_KEYS = new Set(['ts'])

/** 'bytes_sent' becomes 'Bytes Sent', 'ts' becomes 'Time'. */
export function headerOf(key: string): string {
  if (TIME_KEYS.has(key))
    return 'Time'
  return key.split('_').map(w => w === 'id'
    ? 'ID'
    : w.charAt(0).toUpperCase() + w.slice(1)).join(' ')
}

/** The text a cell shows, to size its column. */
function shown(key: string, value: unknown): string {
  if (TIME_KEYS.has(key))
    return '2026-01-31 14:05:09'
  if (value === null || value === undefined)
    return ''
  return typeof value === 'object'
    ? JSON.stringify(value)
    : String(value)
}

/** Width of a column in characters: its longest value, within bounds. */
export function widthOf(key: string, values: unknown[]): number {
  let longest = headerOf(key).length
  for (const v of values)
    longest = Math.max(longest, shown(key, v).length)
  // Room for the filter button of the header.
  return Math.min(MAX_WIDTH, Math.max(MIN_WIDTH, longest + 3))
}

/**
 * The columns of the records in their order, the client first so that it can
 * stay in view while the rest scroll.
 */
export function workbookColumns(records: Record<string, unknown>[], first = 'client'): SheetColumn[] {
  const keys: string[] = []
  const seen = new Set<string>()
  for (const record of records) {
    for (const key of Object.keys(record)) {
      if (!seen.has(key)) {
        seen.add(key)
        keys.push(key)
      }
    }
  }
  const at = keys.indexOf(first)
  if (at > 0)
    keys.unshift(...keys.splice(at, 1))
  return keys.map(key => ({
    key,
    header: headerOf(key),
    width: widthOf(key, records.map(r => r[key])),
  }))
}

/**
 * An Excel date shows the time it holds as is, so a time is moved by the
 * offset of the browser to show local time.
 */
export function localDate(ms: number): Date {
  const date = new Date(ms)
  return new Date(ms - date.getTimezoneOffset() * 60000)
}

function cellOf(key: string, value: unknown): unknown {
  if (TIME_KEYS.has(key) && typeof value === 'number')
    return localDate(value)
  if (value !== null && typeof value === 'object')
    return JSON.stringify(value)
  return value ?? ''
}

/** The rows of the filters sheet: what the export holds and how it was cut. */
export function filterRows(doc: InspectExportDocument): [string, string | number][] {
  const time = (iso: unknown) => typeof iso === 'string' && iso
    ? new Date(iso).toLocaleString()
    : ''
  const rows: [string, string | number][] = [
    [
      'Exported at',
      time(doc.exported_at),
    ],
    ['Table', doc.table],
    [
      'From',
      time(doc.filters.from),
    ],
    [
      'To',
      time(doc.filters.to),
    ],
    [
      'Sort',
      doc.sort
        ? `${doc.sort.column} ${doc.sort.order}`
        : 'newest first',
    ],
    ['Row limit', doc.limit],
    ['Rows', doc.count],
  ]
  for (const [key, value] of Object.entries(doc.filters)) {
    if (key === 'from' || key === 'to')
      continue
    rows.push([
      headerOf(key),
      typeof value === 'object'
        ? JSON.stringify(value)
        : String(value),
    ])
  }
  return rows
}

/**
 * Builds the workbook of a JSON export: the records as a table on the first
 * sheet, with the client column and the header row frozen and every column
 * sized to its values, and the filters on the second.
 */
export async function buildWorkbook(doc: InspectExportDocument, sheetName: string): Promise<Blob> {
  const ExcelJS = (await import('exceljs')).default
  const book = new ExcelJS.Workbook()
  book.created = new Date()

  const sheet = book.addWorksheet(sheetName, {
    views: [
      {
        state: 'frozen',
        xSplit: 1,
        ySplit: 1,
      },
    ],
  })
  const columns = workbookColumns(doc.records)
  sheet.columns = columns.map(c => ({
    key: c.key,
    width: c.width,
    style: TIME_KEYS.has(c.key)
      ? { numFmt: 'yyyy-mm-dd hh:mm:ss' }
      : {},
  }))
  if (doc.records.length) {
    sheet.addTable({
      name: sheetName.replace(/\W/g, ''),
      ref: 'A1',
      headerRow: true,
      style: {
        theme: 'TableStyleMedium2',
        showRowStripes: true,
      },
      columns: columns.map(c => ({
        name: c.header,
        filterButton: true,
      })),
      rows: doc.records.map(r => columns.map(c => cellOf(c.key, r[c.key]))),
    })
  }
  else {
    // A table needs a row; an empty export keeps the header.
    sheet.addRow(columns.map(c => c.header)).font = { bold: true }
  }

  const filters = book.addWorksheet('Filters')
  const rows = filterRows(doc)
  filters.columns = [
    {
      width: Math.max(...rows.map(r => r[0].length)) + 2,
    },
    {
      width: Math.min(MAX_WIDTH * 2, Math.max(...rows.map(r => String(r[1]).length)) + 2),
    },
  ]
  for (const row of rows)
    filters.addRow(row).getCell(1).font = { bold: true }

  const data = await book.xlsx.writeBuffer()
  return new Blob([data], { type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet' })
}
