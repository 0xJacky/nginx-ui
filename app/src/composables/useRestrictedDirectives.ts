import type { VNode } from 'vue'
import type { CosyError } from '@/lib/http/types'

/**
 * Saving configuration with a restricted directive is refused by default. It
 * loads code into Nginx, names a path outside the allowed directories, connects
 * to a container runtime or gives Nginx more rights. An interactive
 * administrator with a verified two-factor session may still apply it by
 * repeating the request with the opt-in, which is what this composable asks for
 * and does.
 *
 * The codes come from internal/config/errors.go, the reasons from
 * RestrictionReason in internal/config/validation.go.
 */
const CONFIG_ERROR_SCOPE = 'config'
const CONFIRM_REQUIRED_CODE = 40022
const TWO_FACTOR_REQUIRED_CODE = 40023

/**
 * Thrown when the save was not applied and the administrator has already been
 * told why: they dismissed the confirmation, or their account has no second
 * factor to confirm with. Callers skip their own error reporting for it, so a
 * dismissed dialog does not look like a failed save and does not discard the
 * content in the editor.
 */
export class RestrictedDirectivesNotAppliedError extends Error {
  constructor() {
    super('Restricted nginx directives were not applied')
    this.name = 'RestrictedDirectivesNotAppliedError'
  }
}

export function isRestrictedDirectivesNotApplied(error: unknown): boolean {
  return error instanceof RestrictedDirectivesNotAppliedError
}

interface RestrictedStatement {
  directive: string
  file: string
  // Missing when the server is older than the reasons.
  reason?: string
  // The path the directive is restricted for. The server leaves it out for an
  // included file, which the administrator may not be able to read.
  path?: string
}

interface RestrictedDirectiveRejection {
  statements: RestrictedStatement[]
  files: string[]
}

// The order in which the dialog explains the reasons.
const KNOWN_REASONS = [
  'code',
  'privileges',
  'container_socket',
  'module_path',
  'include_path',
  'write_path',
  'log_path',
] as const

type KnownReason = typeof KNOWN_REASONS[number]

function isKnownReason(reason?: string): reason is KnownReason {
  return (KNOWN_REASONS as ReadonlyArray<string | undefined>).includes(reason)
}

function explainReason(reason?: KnownReason): string {
  switch (reason) {
    case 'code':
      return $gettext('These directives load, set up or run code or commands with the rights of Nginx, which can include full control over the server.')
    case 'privileges':
      return $gettext('These directives give Nginx more rights than usual. An attack on Nginx can then do more damage to the server.')
    case 'container_socket':
      return $gettext('These directives connect to the control socket of a container runtime such as Docker. Everyone who reaches it through Nginx can control the server.')
    case 'module_path':
      return $gettext('Nginx UI cannot confirm that these modules are in the Nginx modules directory and that only root can change them. A module is code that gets the rights of Nginx. Most modules that a package installs there need no confirmation.')
    case 'include_path':
      return $gettext('These included files are outside the trusted directories, or their path cannot be checked. Nginx applies everything in them, and others may be able to change them. A path in the Nginx configuration directory needs no confirmation.')
    case 'write_path':
      return $gettext('Nginx would write to a path that is protected, outside its usual directories, or cannot be checked. This can damage other files or change how Nginx and the server work. An absolute path in an Nginx log, cache or temp directory needs no confirmation.')
    case 'log_path':
      return $gettext('Nginx would write a log to a path that is protected, outside its log directories, or cannot be checked. This can damage other files or change how Nginx and the server work. An absolute path in the Nginx log directory, usually /var/log/nginx/, needs no confirmation.')
    default:
      return $gettext('These directives can put the server at risk. They may run code in Nginx, use files in protected places, or give others control over the server.')
  }
}

function splitParam(param?: string): string[] {
  if (!param)
    return []
  return param.split(',').map(value => value.trim()).filter(Boolean)
}

function isRestrictedStatement(value: unknown): value is RestrictedStatement {
  if (!value || typeof value !== 'object')
    return false
  const { directive, file, reason, path } = value as Record<string, unknown>
  return typeof directive === 'string' && typeof file === 'string'
    && (reason === undefined || typeof reason === 'string')
    && (path === undefined || typeof path === 'string')
}

/**
 * Reads the statements with their reasons. The names in the first parameter
 * are the complete list on every server version, so a name the reasons do not
 * cover is kept without one: the dialog must mention every directive.
 */
function parseStatements(names: string[], details?: string): RestrictedStatement[] {
  let statements: RestrictedStatement[] = []
  try {
    const parsed: unknown = JSON.parse(details ?? '[]')
    if (Array.isArray(parsed))
      statements = parsed.filter(isRestrictedStatement)
  }
  catch {
    // Not the list this version knows. The names are enough.
  }

  const explained = new Set(statements.map(statement => statement.directive))
  return [
    ...statements,
    ...names.filter(name => !explained.has(name)).map(directive => ({ directive, file: '' })),
  ]
}

/**
 * Reads the rejection out of whichever shape the error arrives in: the
 * interceptor hands callers the response body, while some paths keep the
 * axios error around it.
 */
function parseRejection(error: unknown, code: number): RestrictedDirectiveRejection | null {
  if (!error || typeof error !== 'object')
    return null

  const candidates: unknown[] = [error, (error as { response?: { data?: unknown } }).response?.data]
  for (const candidate of candidates) {
    if (!candidate || typeof candidate !== 'object')
      continue
    const cosyError = candidate as CosyError
    if (cosyError.scope !== CONFIG_ERROR_SCOPE || Number(cosyError.code) !== code)
      continue

    return {
      statements: parseStatements(splitParam(cosyError.params?.[0]), cosyError.params?.[2]),
      files: splitParam(cosyError.params?.[1]),
    }
  }

  return null
}

function listItems(values: string[]) {
  return h(
    'ul',
    { class: 'mb-2 pl-5 list-disc' },
    values.map(value => h('li', { class: 'font-mono text-sm break-all' }, value)),
  )
}

function describeStatement({ directive, file, path }: RestrictedStatement, showFile: boolean): string {
  const statement = path
    ? `${directive} ${path}`
    : directive
  return showFile && file
    ? `${statement} (${file})`
    : statement
}

/** Lists every restricted directive below the reason it is restricted for. */
function describeRejection({ statements, files }: RestrictedDirectiveRejection): VNode[] {
  const reasons = [...KNOWN_REASONS, undefined]
  const sections = reasons.flatMap(reason => {
    const group = statements.filter(statement =>
      (isKnownReason(statement.reason)
        ? statement.reason
        : undefined) === reason)
    if (group.length === 0)
      return []
    return [
      h('p', { class: 'mb-1' }, explainReason(reason)),
      listItems(group.map(statement => describeStatement(statement, files.length > 1))),
    ]
  })

  return [
    ...sections,
    h('p', { class: 'mb-1 font-medium' }, $gettext('Found in')),
    listItems(files),
  ]
}

export function useRestrictedDirectives() {
  // The app's modal plumbing is resolved only when a dialog is actually
  // needed, and through the auto-imported helper rather than an explicit
  // import, because importing it pulls the pinia stores — and the `window`
  // they read as they load — into this module's graph. The site and stream
  // editor stores build this composable while they are constructed, which
  // the store unit tests do without a DOM, and an ordinary save never opens
  // a dialog at all.
  function confirm(rejection: RestrictedDirectiveRejection): Promise<void> {
    const { modal } = useGlobalApp()

    return new Promise((resolve, reject) => {
      modal.confirm({
        title: $gettext('Apply restricted nginx directives?'),
        centered: true,
        closable: true,
        keyboard: true,
        maskClosable: false,
        width: '520px',
        okText: $gettext('Apply anyway'),
        okType: 'danger',
        cancelText: $gettext('Cancel'),
        appContext: getCurrentInstance()?.appContext,
        content: () => h('div', {}, [
          ...describeRejection(rejection),
          h(
            'p',
            { class: 'mb-2' },
            $gettext('Only apply this if you wrote these directives or trust where they came from.'),
          ),
          h(
            'p',
            { class: 'mb-0 opacity-70' },
            $gettext('Such a configuration is not replicated to other nodes. Save it on each node that needs it.'),
          ),
        ]),
        onOk: () => resolve(),
        onCancel: () => reject(new RestrictedDirectivesNotAppliedError()),
      })
    })
  }

  function guideTwoFactorEnrollment(rejection: RestrictedDirectiveRejection) {
    const { modal } = useGlobalApp()

    modal.confirm({
      title: $gettext('Two-factor authentication required'),
      centered: true,
      closable: true,
      width: '520px',
      okText: $gettext('Go to Settings'),
      cancelText: $gettext('Later'),
      appContext: getCurrentInstance()?.appContext,
      content: () => h('div', {}, [
        h(
          'p',
          { class: 'mb-2' },
          $gettext('This configuration has directives that need a two-factor confirmation. To apply it, enable two-factor authentication on your account first.'),
        ),
        ...describeRejection(rejection),
      ]),
      onOk: async () => {
        // The router is loaded here rather than at module scope: this
        // composable is imported by the site and stream editor stores, and
        // the router module reads `window` as it initialises, which the
        // store unit tests do not have.
        const { default: router } = await import('@/routes')
        await router.push('/profile')
      },
    })
  }

  /**
   * Runs `save` and, when the server asks for the restricted-directive
   * confirmation, shows what would be applied and repeats the save with the
   * opt-in once the administrator accepts.
   *
   * The two-factor prompt itself is not opened here: these endpoints already
   * require a verified secure session, so the response interceptor has shown
   * it before this point. An account with no second factor is guided to
   * enrol one instead, since it has nothing to confirm with.
   */
  async function withConfirmation<T>(save: (allowRestrictedDirectives: boolean) => Promise<T>): Promise<T> {
    try {
      return await save(false)
    }
    catch (error) {
      const needsTwoFactor = parseRejection(error, TWO_FACTOR_REQUIRED_CODE)
      if (needsTwoFactor) {
        guideTwoFactorEnrollment(needsTwoFactor)
        throw new RestrictedDirectivesNotAppliedError()
      }

      const rejection = parseRejection(error, CONFIRM_REQUIRED_CODE)
      if (!rejection)
        throw error

      await confirm(rejection)

      return await save(true)
    }
  }

  return { withConfirmation }
}

export default useRestrictedDirectives
