import type { APIRequestContext, APIResponse, Locator, Page, Response } from '@playwright/test'
import { expect } from '@playwright/test'

type LocatorRoot = Locator | Page

interface PersistedUserState {
  secureSessionId?: string
  token?: string
}

export function routeUrl(route: string) {
  return `/#${route.startsWith('/') ? route : `/${route}`}`
}

export async function gotoRoute(page: Page, route: string) {
  const url = routeUrl(route)
  const response = await page.goto(url, { waitUntil: 'domcontentloaded' })

  if (response) {
    expect(response.ok(), `Navigation to ${url} returned ${response.status()}`).toBe(true)
  }
  await expect.poll(() => new URL(page.url()).pathname).toBe('/')
  await expect.poll(() => new URL(page.url()).hash.split('?')[0]).toBe(url.slice(1).split('?')[0])
  await expect(page).not.toHaveURL(/\/login(?:\?|$)/)
}

export function tableRows(root: LocatorRoot) {
  return root.locator('.ant-table-tbody > tr.ant-table-row')
}

export async function expectTableRows(root: LocatorRoot, minimum: number) {
  const rows = tableRows(root)
  await expect.poll(() => rows.count()).toBeGreaterThanOrEqual(minimum)
  return rows
}

export async function expectEmptyTable(root: LocatorRoot) {
  await expect.poll(() => tableRows(root).count()).toBe(0)
  await expect(root.locator('.ant-table-placeholder .ant-empty').first()).toBeVisible()
}

export function waitForApiResponse(
  page: Page,
  pathname: string,
  method: string,
  timeout = 90_000,
): Promise<Response> {
  return page.waitForResponse(response => {
    const url = new URL(response.url())
    return url.pathname === pathname && response.request().method() === method
  }, { timeout })
}

export async function authHeaders(page: Page): Promise<Record<string, string>> {
  const state = await page.evaluate(() => {
    const raw = localStorage.getItem('user')
    return raw ? JSON.parse(raw) as PersistedUserState : {}
  })

  expect(state.token, 'The persisted user store has no access token').toBeTruthy()

  return {
    Authorization: state.token ?? '',
    ...(state.secureSessionId ? { 'X-Secure-Session-ID': state.secureSessionId } : {}),
  }
}

function containsCode(value: unknown, expectedCode: number): boolean {
  if (Array.isArray(value)) {
    return value.some(item => containsCode(item, expectedCode))
  }
  if (value && typeof value === 'object') {
    return Object.entries(value).some(([key, item]) =>
      (key === 'code' && Number(item) === expectedCode) || containsCode(item, expectedCode),
    )
  }
  return false
}

// The same public endpoint the UI reads to decide whether it runs as the demo.
export async function isDemoTarget(request: APIRequestContext) {
  const response = await request.get('/api/icp_settings')
  expect(response.ok(), await response.text()).toBe(true)

  return (await response.json() as { demo?: boolean }).demo === true
}

export async function expectDemoRefusal(response: APIResponse) {
  expect(response.status()).toBe(500)
  expect(response.headers()['content-type']).toContain('application/json')

  const body = await response.json() as unknown
  expect(containsCode(body, 40300), `Expected a nested code 40300 in ${JSON.stringify(body)}`).toBe(true)
}

export function numberFromText(text: string): number {
  const match = text.replaceAll(',', '').match(/-?\d+(?:\.\d+)?/)
  return match ? Number(match[0]) : Number.NaN
}

export async function expectPositiveText(locator: Locator, timeout = 45_000) {
  await expect.poll(async () => numberFromText(await locator.textContent() ?? ''), { timeout }).toBeGreaterThan(0)
}

// Replaces what an Ace editor holds. The text goes in as one insertion, so the
// editor neither indents it nor closes its brackets.
export async function replaceEditorContent(page: Page, editor: Locator, content: string) {
  await expect(editor).toBeVisible()
  await editor.click()
  await page.keyboard.press('ControlOrMeta+a')
  await page.keyboard.insertText(content)
}

// A reload of Nginx closes idle connections, and a request sent over one at
// that moment fails with ECONNRESET. Playwright retries that error only.
export const retryReset = { maxRetries: 3 }

// Sends an authenticated API request and returns the JSON answer.
export async function callApi<T = unknown>(
  page: Page,
  method: 'DELETE' | 'GET' | 'POST',
  path: string,
  data?: unknown,
): Promise<T> {
  const response = await page.request.fetch(path, { ...retryReset, method, data, headers: await authHeaders(page) })
  expect(response.ok(), `${method} ${path}: ${response.status()} ${await response.text()}`).toBe(true)
  const body = await response.text()
  return (body ? JSON.parse(body) : undefined) as T
}

export function rowNamed(page: Page, name: string) {
  return tableRows(page).filter({ has: page.getByText(name, { exact: true }) })
}
