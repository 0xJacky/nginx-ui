import type { CosyError, CosyErrorRecord } from './types'
import { message, notification } from 'antdv-next'

const errors: Record<string, CosyErrorRecord> = {}

interface ErrorResponse {
  response?: {
    data?: unknown
  }
}

// Cosy sends the template and its arguments separately, so a raw message still
// contains {0} style placeholders.
function substituteParams(message: string, params?: string[]): string {
  if (!params?.length)
    return message
  return params.reduce((result, param, index) => result.replaceAll(`{${index}}`, param), message)
}

// The interceptor rejects a dismissed 2FA prompt with an empty message on
// purpose. Reporting a fallback here would surface a bogus server error.
export function isTwoFactorCancelled(error: unknown): boolean {
  if (!error || typeof error !== 'object')
    return false
  return (error as CosyError).code === 'two_factor_cancelled'
}

function resolveCosyMessage(candidate: unknown): string {
  if (!candidate || typeof candidate !== 'object')
    return ''
  const err = candidate as CosyError
  if (typeof err.message !== 'string' || !err.message)
    return ''
  return translateErrorSync(err)
}

export function getErrorMessage(error: unknown, fallback = $gettext('Server error')): string {
  if (typeof error === 'string' && error)
    return error

  if (!error || typeof error !== 'object')
    return fallback

  if (isTwoFactorCancelled(error) || isTwoFactorCancelled((error as ErrorResponse).response?.data))
    return ''

  const errorResponse = error as ErrorResponse
  return resolveCosyMessage(errorResponse.response?.data)
    || resolveCosyMessage(error)
    || fallback
}

export function registerError(scope: string, record: CosyErrorRecord) {
  errors[scope] = record
}

/** Loggable shape of a request failure: no config, request, response body or headers. */
export interface RequestErrorSummary {
  status?: unknown
  code?: unknown
  message?: unknown
}

/** Summarizes any thrown request failure without its credentials-carrying Axios config. */
export function summarizeRequestError(error: unknown): RequestErrorSummary {
  if (!error || typeof error !== 'object') {
    return {
      message: String(error),
    }
  }
  const candidate = error as {
    code?: unknown
    message?: unknown
    response?: { status?: unknown }
  }
  return {
    status: candidate.response?.status,
    code: candidate.code,
    message: candidate.message,
  }
}

// Add new dedupe utility
interface MessageDedupe {
  error: (content: string, duration?: number) => void
}

export function useMessageDedupe(interval = 5000): MessageDedupe {
  const lastMessages = new Map<string, number>()

  return {
    async error(content, duration = 5) {
      const now = Date.now()
      if (!lastMessages.has(content) || (now - (lastMessages.get(content) || 0)) > interval) {
        lastMessages.set(content, now)

        // curd reports save failures through antdv-next's static message holder.
        // The App-context holder renders at the same position, and curd's
        // generic 'Failed to save data' covered the plugin field errors.
        // Sharing the static holder stacks the notices. Remove this when curd
        // accepts a message instance or an onSaveError hook.
        //
        // A toast truncates long text and cannot be closed, so route long
        // failures to a persistent, closable notification instead.
        if (content.length > 80) {
          notification.error({
            key: content,
            title: $gettext('Server error'),
            description: content,
            placement: 'bottomRight',
            duration: false,
            closable: true,
            style: { width: '360px' },
          })
          return
        }
        message.error(content, duration)
      }
    },
  }
}

// Synchronous version for already registered errors
function translateErrorSync(err: CosyError): string {
  const msg = errors?.[err.scope ?? '']?.[err.code ?? '']

  if (msg)
    return substituteParams(msg(), err?.params)

  return substituteParams(fallbackMessage(err), err?.params)
}

function fallbackMessage(err: CosyError): string {
  const message = err?.message ?? 'Server error'
  const translated = $gettext(message)
  return message === 'Server error' && err.httpStatus
    ? `${translated} (HTTP ${err.httpStatus})`
    : translated
}

// Loads the error texts of a scope once, the fallback message covers a failure.
async function loadErrorScope(scope?: string): Promise<void> {
  if (!scope || errors[scope])
    return

  try {
    const errorModule = await import(`@/constants/errors/${scope}.ts`)
    registerError(scope, errorModule.default)
  }
  catch (error) {
    console.error(error)
  }
}

// Asynchronous version that handles dynamic loading
export async function translateError(err: CosyError): Promise<string> {
  await loadErrorScope(err?.scope)
  return translateErrorSync(err)
}

/**
 * Like getErrorMessage, but loads the texts of the error scope first. Meant for
 * requests sent with skipErrHandling, which skip the handler that loads them.
 */
export async function resolveErrorMessage(error: unknown, fallback?: string): Promise<string> {
  const failure = error as (ErrorResponse & Partial<CosyError>) | undefined
  const data = failure?.response?.data as Partial<CosyError> | undefined
  await loadErrorScope(data?.scope ?? failure?.scope)
  return getErrorMessage(error, fallback)
}

export async function handleApiError(err: CosyError, dedupe: MessageDedupe) {
  dedupe.error(await translateError(err))
}

// The response interceptor reports every non-skipErrHandling error through the
// message holder. Call-site catch blocks use these markers to tell an already
// reported API failure apart from a local error they still have to surface.
const apiErrorReported = new WeakSet<object>()

export function markApiErrorReported(error: unknown): void {
  if (error !== null && typeof error === 'object')
    apiErrorReported.add(error)
}

export function isApiErrorReported(error: unknown): boolean {
  return error !== null && typeof error === 'object' && apiErrorReported.has(error)
}
