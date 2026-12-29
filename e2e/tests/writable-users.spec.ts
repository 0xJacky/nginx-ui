import type { Browser, Page } from '@playwright/test'
import { randomUUID } from 'node:crypto'
import { expect, test } from '@playwright/test'
import { authHeaders, callApi, gotoRoute, isDemoTarget, routeUrl, rowNamed, waitForApiResponse } from './helpers'

// Accounts from creation to deletion. Every sign-in uses a context of its own,
// so the session of the administrator is not touched. Needs a writable
// container, see README.md.

const NAME = 'e2e-reader'
// For an account that only exists on the target of this run. It is longer than
// the 20 characters the form once cut a password to without a word.
const PASSWORD = `e2e-${randomUUID()}`

async function submitLogin(page: Page, password: string) {
  await page.goto(routeUrl('/login'))
  await page.getByPlaceholder('Username').fill(NAME)
  await page.getByPlaceholder('Password').fill(password)
  const answered = waitForApiResponse(page, '/api/login', 'POST')
  await page.getByRole('button', { name: 'Login', exact: true }).click()
  return await answered
}

async function freshPage(browser: Browser) {
  const context = await browser.newContext({ storageState: { cookies: [], origins: [] } })
  return await context.newPage()
}

async function findUser(page: Page) {
  const { data } = await callApi<{ data: { id: number, name: string, role: string }[] }>(page, 'GET', '/api/users?page_size=100')
  return data.find(user => user.name === NAME)
}

test.describe.serial('user', () => {
  test.beforeEach(async ({ page, request }) => {
    test.skip(await isDemoTarget(request), 'creates an account')
    await gotoRoute(page, '/users')
  })

  test('is created as a read-only user', async ({ page }) => {
    const leftover = await findUser(page)
    if (leftover)
      await callApi(page, 'DELETE', `/api/users/${leftover.id}?permanent=1`)

    await page.getByRole('main').getByText('Add', { exact: true }).first().click()
    const modal = page.locator('.ant-modal:visible')
    await modal.locator('.ant-form-item').filter({ hasText: 'Username' }).locator('input').fill(NAME)
    await modal.locator('.ant-form-item').filter({ hasText: 'Password' }).locator('input').first().fill(PASSWORD)
    await modal.locator('.ant-form-item').filter({ hasText: 'Role' }).getByRole('combobox').click()
    await page.locator('.ant-select-dropdown:visible .ant-select-item-option').filter({ hasText: /read-only/i }).click()
    const created = waitForApiResponse(page, '/api/users', 'POST')
    await modal.getByRole('button', { name: /^(OK|Ok|Save)$/ }).click()
    const response = await created
    expect(response.ok(), await response.text()).toBe(true)
    expect(response.request().postDataJSON()).toMatchObject({ name: NAME, password: PASSWORD, role: 'read_only' })

    await expect(rowNamed(page, NAME)).toBeVisible()
    expect((await findUser(page))?.role).toBe('read_only')
  })

  test('signs in with the right password only, and cannot change anything', async ({ browser }) => {
    const page = await freshPage(browser)
    expect((await submitLogin(page, `${PASSWORD}x`)).ok()).toBe(false)
    await expect(page).toHaveURL(/\/login/)

    const accepted = await submitLogin(page, PASSWORD)
    expect(accepted.ok(), await accepted.text()).toBe(true)
    await expect(page).not.toHaveURL(/\/login(?:\?|$)/)

    await gotoRoute(page, '/sites/list')
    await expect(rowNamed(page, 'ojbk.me')).toBeVisible()
    await expect(page.getByRole('button', { name: 'Add', exact: true })).toHaveCount(0)
    await expect(page.getByRole('button', { name: 'Duplicate' })).toHaveCount(0)

    // The interface hides the actions; the server refuses them as well.
    const headers = await authHeaders(page)
    for (const [path, data] of [
      ['/api/sites/e2e-readonly', { content: 'server {}' }],
      ['/api/configs', { name: 'e2e-readonly.conf', content: '# e2e\n' }],
      ['/api/users', { name: 'e2e-escalated', password: PASSWORD, role: 'admin' }],
    ] as const) {
      const response = await page.request.post(path, { headers, data })
      expect(response.status(), `${path}: ${await response.text()}`).toBe(403)
    }
    await page.context().close()
  })

  test('loses the session when the account is deleted', async ({ browser, page }) => {
    const other = await freshPage(browser)
    expect((await submitLogin(other, PASSWORD)).ok()).toBe(true)
    await expect(other).not.toHaveURL(/\/login(?:\?|$)/)
    const headers = await authHeaders(other)
    expect((await other.request.get('/api/user', { headers })).ok()).toBe(true)

    const user = await findUser(page)
    await callApi(page, 'DELETE', `/api/users/${user!.id}?permanent=1`)

    expect((await other.request.get('/api/user', { headers })).ok()).toBe(false)
    await other.context().close()
  })
})
