import type { InspectExportFormat, InspectExportOptions } from '@/api/inspect'

/** The formats an export can be written in, by the server. */
export const EXPORT_FORMATS: InspectExportFormat[] = ['csv', 'tsv', 'json', 'ndjson']

/** The stored format, csv for one no longer offered, such as Excel. */
export function exportFormatOf(stored: string): InspectExportFormat {
  return EXPORT_FORMATS.includes(stored as InspectExportFormat)
    ? stored as InspectExportFormat
    : 'csv'
}

/** The name of a downloaded file, with the time in UTC. */
export function exportFileName(kind: InspectExportOptions['kind'], format: InspectExportFormat, at: Date): string {
  const table = kind === 'events'
    ? 'requests'
    : 'findings'
  const stamp = at.toISOString().replace(/[-:]/g, '').replace('T', '-').slice(0, 15)
  return `nginx-ui-${table}-${stamp}.${format}`
}
