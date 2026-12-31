import { beforeEach, describe, expect, test } from 'bun:test'

interface Dialog {
  title: string
  onOk: () => unknown
  onCancel?: () => unknown
}

const dialogs: Dialog[] = []
// What the user does with the next dialog.
let answer: 'accept' | 'dismiss' = 'accept'

Object.assign(globalThis, {
  $gettext: (message: string) => message,
  getCurrentInstance: () => null,
  h: () => ({}),
  useGlobalApp: () => ({
    modal: {
      confirm: (dialog: Dialog) => {
        dialogs.push(dialog)
        if (!dialog.onCancel)
          return
        if (answer === 'accept')
          dialog.onOk()
        else
          dialog.onCancel()
      },
    },
  }),
})

const { isRestrictedDirectivesNotApplied, useRestrictedDirectives } = await import('../src/composables/useRestrictedDirectives')

function rejection(code: number, scope = 'config') {
  return {
    scope,
    code,
    message: 'refused',
    params: ['js_import, load_module', 'nginx.conf'],
  }
}

// Runs a save that the server refuses until it carries the opt-in.
async function run(error: unknown) {
  const attempts: boolean[] = []
  const { withConfirmation } = useRestrictedDirectives()
  const outcome = await withConfirmation(async allow => {
    attempts.push(allow)
    if (!allow)
      throw error
    return 'saved'
  }).catch((reason: unknown) => reason)
  return { attempts, outcome }
}

describe('saving restricted directives', () => {
  beforeEach(() => {
    dialogs.length = 0
    answer = 'accept'
  })

  test('an ordinary save asks nothing and carries no opt-in', async () => {
    const attempts: boolean[] = []
    const result = await useRestrictedDirectives().withConfirmation(async allow => {
      attempts.push(allow)
      return 'saved'
    })
    expect(result).toBe('saved')
    expect(attempts).toEqual([false])
    expect(dialogs).toHaveLength(0)
  })

  test('the save is repeated with the opt-in only after it was confirmed', async () => {
    // The interceptor passes on the body, other paths the error around it.
    for (const error of [
      rejection(40022),
      {
        response: {
          data: rejection(40022),
        },
      },
    ]) {
      dialogs.length = 0
      expect(await run(error)).toEqual({
        attempts: [false, true],
        outcome: 'saved',
      })
      expect(dialogs.map(dialog => dialog.title)).toEqual(['Apply restricted nginx directives?'])
    }
  })

  test('a dismissed confirmation saves nothing', async () => {
    answer = 'dismiss'
    const { attempts, outcome } = await run(rejection(40022))
    expect(attempts).toEqual([false])
    expect(isRestrictedDirectivesNotApplied(outcome)).toBe(true)
  })

  test('an account without a second factor is sent to enrol one', async () => {
    const { attempts, outcome } = await run(rejection(40023))
    expect(attempts).toEqual([false])
    expect(isRestrictedDirectivesNotApplied(outcome)).toBe(true)
    expect(dialogs.map(dialog => dialog.title)).toEqual(['Two-factor authentication required'])
  })

  test('every other error reaches the caller', async () => {
    for (const error of [
      rejection(40022, 'site'),
      rejection(50001),
      rejection(40017),
      // Refused for its path: no confirmation without the server asking.
      rejection(40031),
      rejection(40036),
      new Error('offline'),
      undefined,
    ]) {
      const { attempts, outcome } = await run(error)
      expect(attempts).toEqual([false])
      expect(outcome).toBe(error)
      expect(isRestrictedDirectivesNotApplied(outcome)).toBe(false)
    }
    expect(dialogs).toHaveLength(0)
  })
})
