/**
 * Return a link when it is an http or https URL, and undefined otherwise.
 *
 * Links supplied by a plugin or a catalog are bound to href or passed to
 * window.open, where a URL in another scheme, such as javascript:, would run
 * in this page. The server filters them as well; this covers a response
 * relayed from a node that does not.
 */
export function webLink(link?: string): string | undefined {
  if (!link)
    return undefined

  try {
    const { protocol } = new URL(link)
    if (protocol === 'http:' || protocol === 'https:')
      return link
  }
  catch {
    return undefined
  }

  return undefined
}
