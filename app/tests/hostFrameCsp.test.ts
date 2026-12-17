import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { describe, expect, test } from 'bun:test'

// Remove HTML comments in a single forward scan instead of a regex replace.
// A global replace of /<!--[\s\S]*?-->/ removes one comment per match, but a
// nested comment-like start can leave a second opening marker behind. This
// scanner follows the HTML comment rules instead: the first `-->` after each
// `<!--` closes the comment, and an unterminated comment runs to the end of
// the document, so it removes every comment in one pass.
function stripHtmlComments(html: string): string {
  const commentStart = '<!--'
  const commentEnd = '-->'
  let output = ''
  let cursor = 0

  for (;;) {
    const start = html.indexOf(commentStart, cursor)
    if (start === -1) {
      return output + html.slice(cursor)
    }

    output += html.slice(cursor, start)
    const end = html.indexOf(commentEnd, start + commentStart.length)
    if (end === -1) {
      return output
    }
    cursor = end + commentEnd.length
  }
}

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

function findCspMeta(html: string): Map<string, string> | undefined {
  for (const match of stripHtmlComments(html).matchAll(/<meta\s[^>]*>/gi)) {
    const attributes = metaAttributes(match[0])
    if ((attributes.get('http-equiv') ?? '').trim().toLowerCase() === 'content-security-policy') {
      return attributes
    }
  }

  return undefined
}

describe('html comment stripping', () => {
  test('removes normal and repeated comments', () => {
    expect(stripHtmlComments('a<!-- one -->b<!-- two -->c')).toBe('abc')
  })

  test('removes comments around the meta tag but keeps the tag', () => {
    expect(stripHtmlComments('<!-- before --><meta charset="utf-8"><!-- after -->'))
      .toBe('<meta charset="utf-8">')
  })

  test('drops an unterminated comment to the end of the document', () => {
    expect(stripHtmlComments('a<!-- b<meta charset="utf-8">')).toBe('a')
  })

  test('stops at the first closing marker after a nested comment-like start', () => {
    expect(stripHtmlComments('<!-- <!-- --> -->')).toBe(' -->')
  })
})

describe('host document CSP lookup', () => {
  test('ignores a CSP tag that only appears inside a comment', () => {
    expect(findCspMeta('<!-- <meta http-equiv="Content-Security-Policy" content="frame-src \'self\'"> -->'))
      .toBeUndefined()
  })

  test('ignores a document without a CSP tag', () => {
    expect(findCspMeta('<meta charset="utf-8">')).toBeUndefined()
  })
})

// A plugin page runs in a sandboxed frame and keeps its contentWindow even
// after navigating it away. Without frame-src, another site could navigate
// the frame to itself and call the plugin bridge through that window, so the
// host document must restrict frames to its own origin.
describe('host document frame CSP', () => {
  test('the CSP meta tag restricts frames to exactly \'self\'', () => {
    // A commented-out tag must not satisfy the guard, so comments are removed
    // before the meta tag is read.
    const html = readFileSync(resolve(import.meta.dir, '../index.html'), 'utf8')
    const csp = findCspMeta(html)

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
