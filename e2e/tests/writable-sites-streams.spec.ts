import type { Locator, Page } from '@playwright/test'
import { expect, test } from '@playwright/test'
import { callApi, gotoRoute, isDemoTarget, replaceEditorContent, retryReset, rowNamed, waitForApiResponse } from './helpers'

// Follows a site and a stream from creation to deletion and asks the running
// Nginx, not only the interface, whether each change took effect. Needs a
// writable container, see README.md.

const SITE = 'e2e-lifecycle'
const SITE_COPY = 'e2e-lifecycle-copy'
const HOST = 'e2e-lifecycle.test'
const STREAM = 'e2e-stream'

function siteConfig(version: string) {
  return `server {\n    listen 8080;\n    server_name ${HOST};\n    return 200 "${version}";\n}\n`
}

// What Nginx answers for the host of the site. Hosts it does not know go to
// the interface itself.
async function served(page: Page) {
  const response = await page.request.get('/', { ...retryReset, headers: { Host: HOST } })
  return await response.text()
}

async function configStatus(page: Page, kind: 'sites' | 'streams', name: string) {
  const { data } = await callApi<{ data: { name: string, status: string }[] }>(page, 'GET', `/api/${kind}?page_size=100`)
  return data.find(item => item.name === name)?.status
}

async function removeIfPresent(page: Page, kind: 'sites' | 'streams', name: string) {
  const status = await configStatus(page, kind, name)
  if (!status)
    return
  if (status !== 'disabled')
    await callApi(page, 'POST', `/api/${kind}/${name}/disable`)
  await callApi(page, 'DELETE', `/api/${kind}/${name}`)
}

async function confirmDialog(page: Page) {
  const dialog = page.locator('.ant-modal-confirm:visible')
  await dialog.getByRole('button', { name: 'OK' }).click()
  await expect(dialog).toHaveCount(0)
}

async function chooseSiteStatus(page: Page, row: Locator, status: string) {
  await row.locator('.site-status-select .ant-select').click()
  await page.locator('.ant-select-dropdown:visible .ant-select-item-option').filter({ hasText: status }).click()
}

async function deleteRow(page: Page, row: Locator, path: string) {
  await row.getByRole('button', { name: 'Delete' }).click()
  const deleted = waitForApiResponse(page, path, 'DELETE')
  await page.locator('.ant-popconfirm:visible').getByRole('button', { name: 'OK' }).click()
  expect((await deleted).ok()).toBe(true)
}

test.beforeEach(async ({ page, request }) => {
  test.skip(await isDemoTarget(request), 'changes what the running Nginx serves')
  await gotoRoute(page, '/sites/list')
  // The next navigation gets lost while the router still opens this page.
  await expect(rowNamed(page, 'ojbk.me')).toBeVisible()
})

test.describe.serial('site', () => {
  test('is served once it is enabled in the list', async ({ page }) => {
    await removeIfPresent(page, 'sites', SITE)
    await removeIfPresent(page, 'sites', SITE_COPY)
    await callApi(page, 'POST', `/api/sites/${SITE}`, { content: siteConfig('v1') })
    await callApi(page, 'POST', `/api/sites/${SITE}/advance`, { advanced: true })
    await expect.poll(() => served(page)).not.toBe('v1')

    await page.reload()
    const row = rowNamed(page, SITE)
    await expect(row.getByRole('button', { name: 'Delete' })).toBeEnabled()
    await chooseSiteStatus(page, row, 'Enabled')
    await confirmDialog(page)

    await expect.poll(() => served(page)).toBe('v1')
    expect(await configStatus(page, 'sites', SITE)).toBe('enabled')
    // A site in use cannot be deleted by accident.
    await expect(row.getByRole('button', { name: 'Delete' })).toBeDisabled()
  })

  test('serves an edit after the save, and keeps the old content when nginx -t fails', async ({ page }) => {
    await gotoRoute(page, `/sites/${SITE}`)
    const editor = page.locator('.site-edit-container .ace_editor').first()
    await expect(editor).toContainText('v1')
    const save = async (content: string) => {
      await replaceEditorContent(page, editor, content)
      const saved = waitForApiResponse(page, `/api/sites/${SITE}`, 'POST')
      await page.locator('.ant-pro-footer-toolbar').getByRole('button', { name: 'Save', exact: true }).click()
      return await saved
    }

    expect((await save(siteConfig('v2'))).ok()).toBe(true)
    await expect.poll(() => served(page)).toBe('v2')

    const refused = await save(siteConfig('v3').replace('return', 'no_such_directive'))
    expect(refused.ok()).toBe(false)
    const { config } = await callApi<{ config: string }>(page, 'GET', `/api/sites/${SITE}`)
    expect(config).toContain('v2')
    expect(await served(page)).toBe('v2')

    // The refused text stays in the editor, so it can be corrected there.
    await expect(page.getByText('Nginx Configuration Parse Error')).toBeVisible()
    await expect(editor).toContainText('no_such_directive')
  })

  test('is duplicated as a disabled site', async ({ page }) => {
    await rowNamed(page, SITE).getByRole('button', { name: 'Duplicate' }).click()
    const modal = page.locator('.ant-modal:visible')
    await modal.locator('input').first().fill(SITE_COPY)
    const duplicated = waitForApiResponse(page, `/api/sites/${SITE}/duplicate`, 'POST')
    await modal.getByRole('button', { name: 'OK' }).click()
    expect((await duplicated).ok()).toBe(true)

    await expect(rowNamed(page, SITE_COPY)).toBeVisible()
    expect(await configStatus(page, 'sites', SITE_COPY)).toBe('disabled')
    await deleteRow(page, rowNamed(page, SITE_COPY), `/api/sites/${SITE_COPY}`)
    await expect(rowNamed(page, SITE_COPY)).toHaveCount(0)
  })

  test('is no longer served once it is disabled, and is deleted then', async ({ page }) => {
    const row = rowNamed(page, SITE)
    await chooseSiteStatus(page, row, 'Disabled')
    await confirmDialog(page)
    await expect.poll(() => served(page)).not.toBe('v2')

    await deleteRow(page, row, `/api/sites/${SITE}`)
    await expect(row).toHaveCount(0)
    expect(await configStatus(page, 'sites', SITE)).toBeUndefined()
  })
})

test.describe.serial('stream', () => {
  const content = 'server {\n    listen 127.0.0.1:18999;\n    return "e2e";\n}\n'

  test.beforeEach(async ({ page }) => {
    await gotoRoute(page, '/streams')
    await expect(page.getByText('Manage Streams', { exact: true }).last()).toBeVisible()
    await expect(rowNamed(page, 'ojbk.me')).toHaveCount(0)
  })

  test('is added, edited and enabled', async ({ page }) => {
    await removeIfPresent(page, 'streams', STREAM)
    await page.getByText('Add', { exact: true }).click()
    const modal = page.locator('.ant-modal').filter({ hasText: 'Add Stream' })
    await modal.locator('input').fill(STREAM)
    const added = waitForApiResponse(page, `/api/streams/${STREAM}`, 'POST')
    await modal.getByRole('button', { name: 'OK' }).click()
    expect((await added).ok()).toBe(true)
    await expect(rowNamed(page, STREAM)).toBeVisible()

    await callApi(page, 'POST', `/api/streams/${STREAM}/advance`, { advanced: true })
    await gotoRoute(page, `/streams/${STREAM}`)
    const editor = page.locator('.ace_editor').first()
    await expect(editor).toContainText('server')
    await replaceEditorContent(page, editor, content)
    const saved = waitForApiResponse(page, `/api/streams/${STREAM}`, 'POST')
    await page.locator('.ant-pro-footer-toolbar').getByRole('button', { name: 'Save', exact: true }).click()
    expect((await saved).ok()).toBe(true)

    await gotoRoute(page, '/streams')
    await rowNamed(page, STREAM).locator('.stream-status-select').getByRole('switch').or(
      rowNamed(page, STREAM).locator('.stream-status-select .ant-segmented-item').filter({ hasText: 'Enabled' }),
    ).click()
    await confirmDialog(page)
    await expect.poll(() => configStatus(page, 'streams', STREAM)).toBe('enabled')
  })

  test('keeps a refused edit in the editor until it is corrected', async ({ page }) => {
    await gotoRoute(page, `/streams/${STREAM}`)
    const editor = page.locator('.ace_editor').first()
    await expect(editor).toContainText('e2e')
    const save = async () => {
      const saved = waitForApiResponse(page, `/api/streams/${STREAM}`, 'POST')
      await page.locator('.ant-pro-footer-toolbar').getByRole('button', { name: 'Save', exact: true }).click()
      return await saved
    }

    await replaceEditorContent(page, editor, content.replace('return', 'no_such_directive'))
    expect((await save()).ok()).toBe(false)
    await expect(page.getByText('Nginx Configuration Parse Error')).toBeVisible()
    await expect(page.getByText('Saved successfully')).toHaveCount(0)
    await expect(editor).toContainText('no_such_directive')
    const { config } = await callApi<{ config: string }>(page, 'GET', `/api/streams/${STREAM}`)
    expect(config).toContain('return "e2e"')

    // Error notifications stay open, and they cover the save button.
    for (const notice of await page.locator('.ant-notification-notice').getByRole('button', { name: 'Close' }).all())
      await notice.click()
    await expect(page.locator('.ant-notification-notice')).toHaveCount(0)

    await replaceEditorContent(page, editor, content)
    expect((await save()).ok()).toBe(true)
    await expect(page.getByText('Nginx Configuration Parse Error')).toHaveCount(0)
  })

  test('that Nginx refuses is not left enabled', async ({ page }) => {
    await callApi(page, 'POST', `/api/streams/${STREAM}/disable`)
    // Valid on its own, but the zone it refers to does not exist.
    await callApi(page, 'POST', `/api/streams/${STREAM}`, {
      content: content.replace('return', 'limit_conn no_such_zone 1;\n    return'), overwrite: true,
    })

    await page.reload()
    await rowNamed(page, STREAM).locator('.stream-status-select').getByRole('switch').click()
    const refused = waitForApiResponse(page, `/api/streams/${STREAM}/enable`, 'POST')
    await confirmDialog(page)
    expect((await refused).ok()).toBe(false)
    await expect(page.locator('.ant-message')).toContainText('Failed to enable')
    expect(await configStatus(page, 'streams', STREAM)).toBe('disabled')
  })

  test('is deleted', async ({ page }) => {
    await deleteRow(page, rowNamed(page, STREAM), `/api/streams/${STREAM}`)
    await expect(rowNamed(page, STREAM)).toHaveCount(0)
    expect(await configStatus(page, 'streams', STREAM)).toBeUndefined()
  })
})
