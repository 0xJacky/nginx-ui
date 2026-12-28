import type { InspectExportOptions } from '@/api/inspect'
import { describe, expect, test } from 'bun:test'
import { exportParams } from '@/api/inspect'
import { EXPORT_FORMATS, exportFileName, exportFormatOf } from '@/views/inspect/exportFile'

// The server writes the file: its columns, the filters it starts with and an
// empty export are covered by internal/inspect/export_test.go.

const options: InspectExportOptions = {
  kind: 'events',
  format: 'json',
  limit: 10000,
  sort: { column: 'bytes_sent', desc: true },
}

describe('exportFormatOf', () => {
  test('keeps the formats the server writes', () => {
    for (const format of EXPORT_FORMATS)
      expect(exportFormatOf(format)).toBe(format)
  })

  test('falls back to csv for the workbook of an earlier build and anything else', () => {
    expect(exportFormatOf('xlsx')).toBe('csv')
    expect(exportFormatOf('')).toBe('csv')
  })
})

describe('exportFileName', () => {
  const at = new Date(Date.UTC(2026, 0, 31, 14, 5, 9))

  test('names the table, the time and the format', () => {
    expect(exportFileName('events', 'csv', at)).toBe('nginx-ui-requests-20260131-140509.csv')
    expect(exportFileName('findings', 'ndjson', at)).toBe('nginx-ui-findings-20260131-140509.ndjson')
  })
})

describe('exportParams', () => {
  test('sends every filter that was set, the sort and the row limit', () => {
    const where = '{"op":"and","groups":[]}'
    expect(exportParams({
      from: 1769864400,
      to: 1769868000,
      method: 'GET',
      host: '',
      flagged: false,
      where,
    }, options)).toEqual({
      from: 1769864400,
      to: 1769868000,
      method: 'GET',
      where,
      table: 'events',
      format: 'json',
      limit: 10000,
      sort: 'bytes_sent',
      order: 'desc',
    })
  })

  test('keeps the kind of request apart from the table', () => {
    const findings: InspectExportOptions = { ...options, kind: 'findings', sort: null }
    expect(exportParams({ kind: 'stream' }, findings)).toEqual({
      kind: 'stream',
      table: 'findings',
      format: 'json',
      limit: 10000,
    })
  })

  test('sorts ascending', () => {
    const ascending: InspectExportOptions = {
      ...options,
      sort: { column: 'ts', desc: false },
    }
    expect(exportParams({}, ascending)).toMatchObject({
      sort: 'ts',
      order: 'asc',
    })
  })
})
