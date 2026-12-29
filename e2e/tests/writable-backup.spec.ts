import type { APIRequestContext, Page } from '@playwright/test'
import { expect, test } from '@playwright/test'
import { callApi, gotoRoute, isDemoTarget, waitForApiResponse } from './helpers'

// Takes a backup, damages the configuration and brings it back, all through
// the interface. Only the Nginx configuration is restored: restoring Nginx UI
// itself replaces the accounts and restarts the target under the other specs.
// Needs a writable container, see README.md.

const FILE = 'e2e-backup.conf'
const PATH = `conf.d/${FILE}`

async function storedContent(page: Page) {
  return (await callApi<{ content: string }>(page, 'GET', `/api/config?path=${encodeURIComponent(PATH)}`)).content
}

async function restore(page: Page, archive: string, token: string) {
  await gotoRoute(page, '/backup/backup-and-restore')
  await page.locator('.ant-upload input[type="file"]').first().setInputFiles(archive)
  await page.getByPlaceholder('Please enter the security token received during backup').fill(token)
  await page.getByRole('checkbox', { name: 'Restore Nginx UI Configuration' }).uncheck()
  await expect(page.getByRole('checkbox', { name: 'Restore Nginx Configuration' })).toBeChecked()
  const restored = waitForApiResponse(page, '/api/restore', 'POST')
  await page.getByRole('button', { name: 'Start Restore' }).click()
  return await restored
}

async function isUp(request: APIRequestContext) {
  return await request.get('/healthz').then(response => response.ok(), () => false)
}

// A restore answers first and restarts Nginx two seconds later. Without this
// wait, the restart would hit whatever runs next.
async function waitForNginxRestart(request: APIRequestContext) {
  await expect.poll(() => isUp(request), { intervals: [100] }).toBe(false)
  await expect.poll(() => isUp(request)).toBe(true)
}

test('a downloaded backup restores the Nginx configuration', async ({ page, request }, testInfo) => {
  test.skip(await isDemoTarget(request), 'the demo refuses backups')
  test.setTimeout(120_000)

  await gotoRoute(page, '/backup/backup-and-restore')
  await callApi(page, 'POST', '/api/configs', { base_dir: 'conf.d', name: FILE, content: '# before\n', overwrite: true })

  const downloaded = page.waitForEvent('download')
  await page.getByRole('button', { name: 'Create Backup' }).click()
  const archive = testInfo.outputPath('backup.zip')
  await (await downloaded).saveAs(archive)
  const modal = page.locator('.ant-modal').filter({ hasText: 'Security Token Information' })
  const token = (await modal.locator('.token-text').innerText()).trim()
  expect(token).not.toBe('')
  await modal.getByRole('button', { name: 'OK' }).click()

  await callApi(page, 'POST', '/api/config', { path: PATH, content: '# after\n' })
  expect(await storedContent(page)).toBe('# after\n')

  // Another token opens nothing and changes nothing.
  const [key, iv] = token.split(':')
  const refused = await restore(page, archive, [[...key].reverse().join(''), iv].join(':'))
  expect(refused.ok()).toBe(false)
  expect(await storedContent(page)).toBe('# after\n')

  const restored = await restore(page, archive, token)
  expect(restored.ok(), await restored.text()).toBe(true)
  expect(await storedContent(page)).toBe('# before\n')
  await waitForNginxRestart(request)

  await callApi(page, 'POST', '/api/config_delete', { base_path: 'conf.d', name: FILE })
})
