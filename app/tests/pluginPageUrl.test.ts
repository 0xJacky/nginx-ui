import { describe, expect, test } from 'bun:test'
import { pluginPageSrc } from '../src/plugin/pageUrl'

describe('pluginPageSrc', () => {
  test('keeps the leading pages segment out of the route', () => {
    expect(pluginPageSrc('official.alpha', 'pages/status.html'))
      .toBe('./plugins/official.alpha/pages/status.html')
  })

  test('accepts a legacy file without the pages prefix', () => {
    expect(pluginPageSrc('official.alpha', 'status.html'))
      .toBe('./plugins/official.alpha/pages/status.html')
  })

  test('encodes every path segment', () => {
    expect(pluginPageSrc('official.alpha', 'pages/nested/a b.html'))
      .toBe('./plugins/official.alpha/pages/nested/a%20b.html')
  })

  test('does not strip a segment that only starts with pages', () => {
    expect(pluginPageSrc('official.alpha', 'pages-lib/x.html'))
      .toBe('./plugins/official.alpha/pages/pages-lib/x.html')
  })

  test('encodes the plugin id', () => {
    expect(pluginPageSrc('com.example/beta', 'pages/x.html'))
      .toBe('./plugins/com.example%2Fbeta/pages/x.html')
  })

  test('removes only one leading pages segment', () => {
    expect(pluginPageSrc('x', 'pages/pages/x.html'))
      .toBe('./plugins/x/pages/pages/x.html')
  })
})
