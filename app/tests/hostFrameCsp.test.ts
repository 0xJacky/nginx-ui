import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, test } from 'bun:test'

// The attribute reader accepts either attribute order and either quote style,
// so the guard does not depend on how the tag happens to be written.
function metaAttributes(tag: string): Map<string, string> {
  const attributes = new Map<string, string>()
  const pattern = /([a-z_:][\w:.-]*)\s*=\s*(?:"([^"]*)"|'([^']*)')/gi

  for (const match of tag.matchAll(pattern)) {
    attributes.set(match[1].toLowerCase(), match[2] ?? match[3] ?? '')
  }

  return attributes
}

// A plugin page runs in a sandboxed frame and keeps its contentWindow even
// after navigating it away. Without frame-src, another site could navigate
// the frame to itself and call the plugin bridge through that window, so the
// host document must restrict frames to its own origin.
describe('host document frame CSP', () => {
  test('the CSP meta tag restricts frames to exactly \'self\'', () => {
    // Strip comments first: a commented-out tag must not satisfy the guard.
    const html = readFileSync(resolve(import.meta.dir, '../index.html'), 'utf8')
      .replace(/<!--[\s\S]*?-->/g, '')

    let csp: Map<string, string> | undefined
    for (const match of html.matchAll(/<meta\s[^>]*>/gi)) {
      const attributes = metaAttributes(match[0])
      if ((attributes.get('http-equiv') ?? '').trim().toLowerCase() === 'content-security-policy') {
        csp = attributes
        break
      }
    }

    expect(csp).toBeDefined()

    const directives = (csp?.get('content') ?? '')
      .split(';')
      .map(directive => directive.trim().split(/\s+/).filter(Boolean))
      .filter(tokens => tokens.length > 0)
    const frameSrc = directives.filter(tokens => tokens[0].toLowerCase() === 'frame-src')

    // Exactly one directive whose only source is 'self'; any extra source,
    // such as another origin, must fail the test.
    expect(frameSrc).toHaveLength(1)
    expect(frameSrc[0].map(token => token.toLowerCase())).toEqual(['frame-src', '\'self\''])
  })
})
