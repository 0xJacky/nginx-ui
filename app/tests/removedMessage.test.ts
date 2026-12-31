import { readFileSync } from 'node:fs'
import { describe, expect, test } from 'bun:test'

const translations: Record<string, string> = {
  'the message was removed during an update because it may contain a credential': 'entfernt',
}
Object.assign(globalThis, {
  $gettext: (message: string) => translations[message] ?? message,
})
const { localizeRemovedMessage } = await import('../src/lib/helper/removedMessage')

describe('a stored message whose text an update removed', () => {
  const removed = Object.keys(translations)[0]

  test('is translated behind the wording that stayed', () => {
    expect(localizeRemovedMessage(`plugin rpc error: ${removed}`)).toBe('plugin rpc error: entfernt')
    expect(localizeRemovedMessage(removed)).toBe('entfernt')
  })

  test('leaves every other message alone', () => {
    expect(localizeRemovedMessage('dial tcp: connection refused')).toBe('dial tcp: connection refused')
    expect(localizeRemovedMessage('')).toBe('')
    expect(localizeRemovedMessage(undefined)).toBeUndefined()
  })

  test('has the text the server stores', () => {
    const source = readFileSync(new URL('../../internal/plugin/storedmessages/text.go', import.meta.url), 'utf8')
    expect(source).toContain(`const Removed = "${removed}"`)
  })
})
