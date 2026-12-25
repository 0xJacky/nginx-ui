import type { InspectExportDocument } from '@/api/inspect'
import { describe, expect, test } from 'bun:test'
import ExcelJS from 'exceljs'
import { buildWorkbook, filterRows, headerOf, localDate, widthOf, workbookColumns } from '@/views/inspect/exportWorkbook'

const doc: InspectExportDocument = {
  exported_at: '2026-01-31T14:05:09Z',
  table: 'requests',
  filters: {
    from: '2026-01-31T13:00:00Z',
    to: '2026-01-31T14:00:00Z',
    method: 'GET',
    where: { op: 'and', groups: [] },
  },
  sort: { column: 'bytes_sent', order: 'desc' },
  limit: 10000,
  records: [
    {
      id: 1,
      ts: Date.UTC(2026, 0, 31, 13, 30),
      kind: 'http',
      client: '203.0.113.7',
      host: 'example.com',
      path: '/a',
      status: 200,
    },
    {
      id: 2,
      ts: Date.UTC(2026, 0, 31, 13, 31),
      kind: 'http',
      client: '2001:db8::1234:5678:9abc',
      host: 'example.com',
      path: `/${'x'.repeat(200)}`,
      status: 404,
    },
  ],
  count: 2,
}

describe('workbook columns', () => {
  test('puts the client first and keeps the rest in order', () => {
    expect(workbookColumns(doc.records).map(c => c.key)).toEqual([
      'client',
      'id',
      'ts',
      'kind',
      'host',
      'path',
      'status',
    ])
    expect(workbookColumns([
      { a: 1, b: 2 },
    ]).map(c => c.key)).toEqual(['a', 'b'])
  })

  test('names columns for people', () => {
    expect(headerOf('bytes_sent')).toBe('Bytes Sent')
    expect(headerOf('ts')).toBe('Time')
    expect(headerOf('event_id')).toBe('Event ID')
  })

  test('sizes a column to its longest value within bounds', () => {
    expect(widthOf('id', [1, 2])).toBe(8)
    expect(widthOf('client', ['2001:db8::1234:5678:9abc'])).toBe(27)
    expect(widthOf('path', [
      'x'.repeat(500),
    ])).toBe(60)
  })

  test('shows the time of the browser', () => {
    const ms = Date.UTC(2026, 0, 31, 13, 30)
    expect(localDate(ms).getTime()).toBe(ms - new Date(ms).getTimezoneOffset() * 60000)
  })
})

describe('filter rows', () => {
  test('lists the export and every filter that was set', () => {
    const rows = Object.fromEntries(filterRows(doc))
    expect(rows.Table).toBe('requests')
    expect(rows.Sort).toBe('bytes_sent desc')
    expect(rows['Row limit']).toBe(10000)
    expect(rows.Rows).toBe(2)
    expect(rows.Method).toBe('GET')
    expect(rows.Where).toBe('{"op":"and","groups":[]}')
    expect(rows.From).not.toBe('')
  })
})

describe('buildWorkbook', () => {
  test('writes the records as a frozen table and the filters on a second sheet', async () => {
    const blob = await buildWorkbook(doc, 'Requests')
    const book = new ExcelJS.Workbook()
    await book.xlsx.load(await blob.arrayBuffer())

    const [records, filters] = book.worksheets
    expect(records.name).toBe('Requests')
    expect(filters.name).toBe('Filters')
    expect(records.views[0]).toMatchObject({ state: 'frozen', xSplit: 1, ySplit: 1 })
    expect(records.getCell('A1').value).toBe('Client')
    expect(records.getCell('A2').value).toBe('203.0.113.7')
    expect(records.getCell('C2').value).toBeInstanceOf(Date)
    expect(records.getColumn(1).width).toBe(27)
    expect(records.rowCount).toBe(3)
    expect(Object.keys((records as unknown as { tables: Record<string, unknown> }).tables)).toEqual(['Requests'])
    expect(filters.getCell('A2').value).toBe('Table')
  })

  test('keeps an empty export readable', async () => {
    const blob = await buildWorkbook({ ...doc, records: [], count: 0 }, 'Requests')
    const book = new ExcelJS.Workbook()
    await book.xlsx.load(await blob.arrayBuffer())
    expect(book.worksheets.map(s => s.name)).toEqual(['Requests', 'Filters'])
  })
})
