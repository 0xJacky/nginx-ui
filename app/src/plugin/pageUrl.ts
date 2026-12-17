/**
 * Builds the iframe source of a zero-build plugin page.
 *
 * The manifest `file` is package-relative and may start with `pages/`, while
 * the page route already supplies a `pages/` segment, so that single leading
 * segment is dropped here to avoid requesting `pages/pages/<file>`.
 */
export function pluginPageSrc(pluginId: string, file: string): string {
  const segments = file.split('/')
  if (segments[0] === 'pages')
    segments.shift()

  const encodedFile = segments.map(segment => encodeURIComponent(segment)).join('/')
  return `./plugins/${encodeURIComponent(pluginId)}/pages/${encodedFile}`
}
