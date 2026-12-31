import { beforeEach, describe, expect, test } from 'bun:test'

interface Dialog {
  title: string
  content: () => Node
  onOk: () => unknown
  onCancel?: () => unknown
}

interface Node {
  tag: string
  children: string | Node[]
}

function linesOf(node: Node): string[] {
  if (typeof node.children === 'string') {
    return [
      node.tag === 'li'
        ? `- ${node.children}`
        : node.children,
    ]
  }
  return node.children.flatMap(linesOf)
}

const dialogs: Dialog[] = []
// What the user does with the next dialog.
let answer: 'accept' | 'dismiss' = 'accept'

Object.assign(globalThis, {
  $gettext: (message: string) => message,
  getCurrentInstance: () => null,
  h: (tag: string, _props: unknown, children: string | Node[]) => ({
    tag,
    children,
  }),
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

interface Statement {
  directive: string
  file: string
  reason?: string
  path?: string
}

// What the dialog for this refusal says.
async function dialogText(code: number, params: string[]) {
  dialogs.length = 0
  await run({
    scope: 'config',
    code,
    message: 'refused',
    params,
  })
  expect(dialogs).toHaveLength(1)
  return linesOf(dialogs[0].content())
}

function textFor(code: number, statements: Statement[]) {
  return dialogText(code, [
    statements.map(statement => statement.directive).join(', '),
    [
      ...new Set(statements.map(statement => statement.file)),
    ].join(', '),
    JSON.stringify(statements),
  ])
}

const file = '/etc/nginx/nginx.conf'
const reasons: Array<[Statement, string, string]> = [
  [
    { directive: 'js_import', file, reason: 'code' },
    '- js_import',
    'load, set up or run code or commands',
  ],
  [
    { directive: 'user', file, reason: 'privileges' },
    '- user',
    'more rights than usual',
  ],
  [
    { directive: 'proxy_pass', file, reason: 'container_socket' },
    '- proxy_pass',
    'control socket of a container runtime',
  ],
  [
    {
      directive: 'load_module',
      file,
      reason: 'module_path',
      path: '/data/a.so',
    },
    '- load_module /data/a.so',
    'cannot confirm that these modules are in the Nginx modules directory',
  ],
  [
    {
      directive: 'include',
      file,
      reason: 'include_path',
      path: '/data/*.conf',
    },
    '- include /data/*.conf',
    'outside the trusted directories',
  ],
  [
    {
      directive: 'pid',
      file,
      reason: 'write_path',
      path: '/etc/nginx/a.pid',
    },
    '- pid /etc/nginx/a.pid',
    'Nginx would write to a path',
  ],
  [
    {
      directive: 'access_log',
      file,
      reason: 'log_path',
      path: '/etc/nginx/logs/a,b.log',
    },
    '- access_log /etc/nginx/logs/a,b.log',
    'usually /var/log/nginx/, needs no confirmation',
  ],
]
const unknownReason = 'can put the server at risk'

describe('explaining a restricted directive', () => {
  beforeEach(() => {
    answer = 'dismiss'
  })

  for (const code of [40022, 40023]) {
    for (const [statement, item, explanation] of reasons) {
      test(`${code} explains only ${statement.reason}`, async () => {
        const lines = await textFor(code, [statement])
        expect(lines[lines.indexOf(item) - 1]).toContain(explanation)
        for (const [, , other] of reasons.filter(([{ reason }]) => reason !== statement.reason))
          expect(lines.join('\n')).not.toContain(other)
        expect(lines.join('\n')).not.toContain(unknownReason)
        expect(lines).toContain(`- ${file}`)
      })
    }

    test(`${code} lists every directive below its own reason`, async () => {
      const lines = await textFor(code, reasons.map(([statement]) => statement))
      for (const [, item, explanation] of reasons)
        expect(lines[lines.indexOf(item) - 1]).toContain(explanation)
    })

    test(`${code} from an older server names the directives without claiming a reason`, async () => {
      const lines = await dialogText(code, ['access_log, js_import', file])
      const start = lines.indexOf('- access_log')
      expect(lines[start - 1]).toContain(unknownReason)
      expect(lines[start + 1]).toBe('- js_import')
      for (const [, , explanation] of reasons)
        expect(lines.join('\n')).not.toContain(explanation)
    })
  }

  test('two paths of one directive are both listed', async () => {
    const lines = await textFor(40022, ['/etc/nginx/a.log', '/data/b.log'].map(path => ({
      directive: 'access_log',
      file,
      reason: 'log_path',
      path,
    })))
    expect(lines).toContain('- access_log /etc/nginx/a.log')
    expect(lines).toContain('- access_log /data/b.log')
  })

  test('with several files, each directive names its own', async () => {
    const lines = await textFor(40022, [
      { directive: 'js_import', file, reason: 'code' },
      { directive: 'access_log', file: '/etc/nginx/conf.d/a.conf', reason: 'log_path' },
    ])
    expect(lines).toContain(`- js_import (${file})`)
    expect(lines).toContain('- access_log (/etc/nginx/conf.d/a.conf)')
  })

  test('no directive is left out, whatever the details hold', async () => {
    for (const details of [
      'not json',
      'null',
      '{}',
      '[]',
      '[null, 1, {"directive": "js_import"}, {"directive": 1, "file": ""}]',
      JSON.stringify([
        { directive: 'js_import', file, reason: 'code' },
      ]),
      JSON.stringify([
        { directive: 'js_import', file, reason: 'a later reason' },
      ]),
    ]) {
      const lines = await dialogText(40022, ['js_import, access_log', file, details])
      expect(lines).toContain('- js_import')
      expect(lines.indexOf('- access_log')).toBeGreaterThan(lines.findIndex(line => line.includes(unknownReason)))
      expect(lines.join('\n')).toContain(unknownReason)
    }
  })
})
