import { expect, test } from '@playwright/test'
import { callApi, gotoRoute, isDemoTarget } from './helpers'

interface Settings {
  node: { name: string, icp_number: string }
}

// Needs a writable container, see README.md.
test('a changed preference is stored and leaves the others alone', async ({ page, request }) => {
  test.skip(await isDemoTarget(request), 'the demo refuses settings')

  await gotoRoute(page, '/preference?tab=node')
  const before = await callApi<Settings>(page, 'GET', '/api/settings')
  const name = page.locator('[data-setting-path="node.name"] input')
  await expect(name).toHaveValue(before.node.name)

  const change = async (value: string) => {
    await name.fill(value)
    const saved = page.waitForResponse(response =>
      new URL(response.url()).pathname.startsWith('/api/settings') && response.request().method() === 'POST')
    await page.getByRole('button', { name: 'Save', exact: true }).click()
    expect((await saved).ok()).toBe(true)
  }

  const renamed = `e2e-${Date.now()}`
  await change(renamed)
  await page.reload()
  await expect(name).toHaveValue(renamed)
  const after = await callApi<Settings>(page, 'GET', '/api/settings')
  expect(after).toEqual({ ...before, node: { ...before.node, name: renamed } })

  await change(before.node.name)
  expect(await callApi<Settings>(page, 'GET', '/api/settings')).toEqual(before)
})
