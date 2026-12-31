// The text an update stored in place of what a plugin had said. Keep it equal to
// Removed in internal/plugin/storedmessages/text.go.
const REMOVED_MESSAGE = 'the message was removed during an update because it may contain a credential'

/** Translates the part of a stored message that says that a text was removed. */
export function localizeRemovedMessage(message: string): string
export function localizeRemovedMessage(message?: string): string | undefined
export function localizeRemovedMessage(message?: string) {
  if (!message?.includes(REMOVED_MESSAGE))
    return message
  return message.replaceAll(
    REMOVED_MESSAGE,
    () => $gettext('the message was removed during an update because it may contain a credential'),
  )
}
