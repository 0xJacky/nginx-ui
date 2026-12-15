/**
 * Text a plugin supplied, translated when the plugin registered a translation
 * for it. Absent or empty text stays an empty string.
 */
export function translatePluginText(text: string | undefined): string {
  return text
    ? $gettext(text)
    : ''
}
