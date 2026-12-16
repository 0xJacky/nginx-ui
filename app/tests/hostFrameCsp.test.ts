import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, test } from 'bun:test'

// A plugin page runs in a sandboxed frame and keeps its contentWindow even
// after navigating it away. Without frame-src, another site could navigate
// the frame to itself and call the plugin bridge through that window, so the
// host document must restrict frames to its own origin.
describe('host document frame CSP', () => {
  test('the CSP meta tag restricts frames to \'self\'', () => {
    const html = readFileSync(resolve(import.meta.dir, '../index.html'), 'utf8')
    const meta = html.match(/<meta[^>]*http-equiv="Content-Security-Policy"[^>]*>/i)?.[0]

    expect(meta).toBeDefined()
    expect(meta).toContain('frame-src \'self\'')
  })
})
