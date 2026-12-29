import type { Page } from '@playwright/test'
import { expect, test } from '@playwright/test'
import { callApi, gotoRoute, isDemoTarget, replaceEditorContent, rowNamed, waitForApiResponse } from './helpers'

// Edits files the running Nginx loads, through the interface and against the
// real `nginx -t`. The demo shares one instance between its visitors, so this
// needs a writable container, see README.md.

const DIR = 'conf.d'
// Sorts after nginx-ui.conf: the first server of a port answers for every host
// without a server of its own, and that has to stay the interface.
const FILE = 'zz-e2e-lifecycle.conf'
const RENAMED = 'zz-e2e-lifecycle-renamed.conf'

function serverBlock(version: string) {
  return `server {\n    listen 8080;\n    server_name e2e-config.test;\n    return 200 "${version}";\n}\n`
}

async function storedContent(page: Page, name: string) {
  const config = await callApi<{ content: string }>(page, 'GET', `/api/config?path=${encodeURIComponent(`${DIR}/${name}`)}`)
  return config.content
}

async function removeIfPresent(page: Page, name: string) {
  const { data } = await callApi<{ data: { name: string }[] }>(page, 'GET', `/api/configs?dir=${DIR}&page_size=100`)
  if (data.some(file => file.name === name))
    await callApi(page, 'POST', '/api/config_delete', { base_path: DIR, name })
}

async function openEditor(page: Page, name: string) {
  await gotoRoute(page, `/config/${name}/edit?basePath=${DIR}`)
  const editor = page.locator('.ace_editor').first()
  await expect(editor).toContainText('server_name')
  return editor
}

async function save(page: Page, path: string) {
  const saved = waitForApiResponse(page, path, 'POST')
  await page.getByRole('button', { name: 'Save', exact: true }).first().click()
  return await saved
}

test.describe.serial('configuration files', () => {
  test.beforeEach(async ({ page, request }) => {
    test.skip(await isDemoTarget(request), 'changes the configuration of the running Nginx')
    await gotoRoute(page, '/config')
    // The next navigation gets lost while the router still opens this page.
    await expect(rowNamed(page, DIR)).toBeVisible()
  })

  test('a file is created from the list', async ({ page }) => {
    await removeIfPresent(page, FILE)
    await removeIfPresent(page, RENAMED)

    await gotoRoute(page, `/config?dir=${DIR}`)
    await page.getByRole('button', { name: 'Create File' }).click()
    await expect(page).toHaveURL(/#\/config\/add/)
    await page.locator('.ant-form-item').filter({ hasText: /^Name/ }).locator('input').fill(FILE)
    await replaceEditorContent(page, page.locator('.ace_editor').first(), serverBlock('v1'))

    const created = await save(page, '/api/configs')
    expect(created.ok(), await created.text()).toBe(true)
    expect(await storedContent(page, FILE)).toBe(serverBlock('v1'))
  })

  test('a content that fails nginx -t is refused and the file stays as it was', async ({ page }) => {
    const editor = await openEditor(page, FILE)
    await replaceEditorContent(page, editor, serverBlock('v1').replace('return', 'no_such_directive'))

    const refused = await save(page, '/api/config')
    expect(refused.ok()).toBe(false)
    expect(await refused.text()).toContain('no_such_directive')

    // What was typed is still there to be corrected.
    await expect(editor).toContainText('no_such_directive')
    expect(await storedContent(page, FILE)).toBe(serverBlock('v1'))
  })

  test('an earlier version is restored from the history', async ({ page }) => {
    let editor = await openEditor(page, FILE)
    await replaceEditorContent(page, editor, serverBlock('v2'))
    expect((await save(page, '/api/config')).ok()).toBe(true)
    expect(await storedContent(page, FILE)).toBe(serverBlock('v2'))

    editor = await openEditor(page, FILE)
    await expect(editor).toContainText('v2')
    await page.getByRole('button', { name: 'History' }).click()
    const history = page.locator('.ant-modal').filter({ hasText: 'Configuration History' })
    await history.locator('.ant-table-tbody .ant-checkbox-input').first().check()
    await history.getByRole('button', { name: 'Compare with Current' }).click()
    await page.getByRole('button', { name: 'Restore this version' }).first().click()
    await expect(editor).toContainText('v1')

    expect((await save(page, '/api/config')).ok()).toBe(true)
    expect(await storedContent(page, FILE)).toBe(serverBlock('v1'))
  })

  test('a file is renamed and keeps its history', async ({ page }) => {
    await gotoRoute(page, `/config?dir=${DIR}`)
    await rowNamed(page, FILE).getByRole('button', { name: 'Rename' }).click()
    const modal = page.locator('.ant-modal').filter({ hasText: 'Original name' })
    await modal.locator('input').first().fill(RENAMED)
    const renamed = waitForApiResponse(page, '/api/config_rename', 'POST')
    await modal.getByRole('button', { name: 'OK' }).click()
    expect((await renamed).ok()).toBe(true)

    await expect(rowNamed(page, RENAMED)).toBeVisible()
    await expect(rowNamed(page, FILE)).toHaveCount(0)

    await openEditor(page, RENAMED)
    await page.getByRole('button', { name: 'History' }).click()
    const history = page.locator('.ant-modal').filter({ hasText: 'Configuration History' })
    await expect.poll(() => history.locator('.ant-table-tbody > tr.ant-table-row').count()).toBeGreaterThan(0)
  })

  test('deleting a file takes the typed confirmation', async ({ page }) => {
    await gotoRoute(page, `/config?dir=${DIR}`)
    await rowNamed(page, RENAMED).getByRole('button', { name: 'Delete' }).click()
    const modal = page.locator('.ant-modal').filter({ hasText: 'Delete Confirmation' })
    const confirm = modal.getByRole('button', { name: 'Delete', exact: true })
    await expect(confirm).toBeDisabled()
    await modal.getByPlaceholder('Delete').fill('Delete')
    const deleted = waitForApiResponse(page, '/api/config_delete', 'POST')
    await confirm.click()
    expect((await deleted).ok()).toBe(true)

    await expect(rowNamed(page, RENAMED)).toHaveCount(0)
    const { data } = await callApi<{ data: { name: string }[] }>(page, 'GET', `/api/configs?dir=${DIR}&page_size=100`)
    expect(data.map(file => file.name)).not.toContain(RENAMED)
  })
})
