import { expect, test } from '@playwright/test'
import { authHeaders, expectDemoRefusal, gotoRoute, isDemoTarget } from './helpers'

const PAGES = ['overview', 'traffic', 'events', 'findings', 'clients']

test('the intelligence pages say that traffic inspection is turned off', async ({ page }) => {
  const errors: string[] = []
  page.on('pageerror', error => errors.push(error.message))
  for (const name of PAGES) {
    await gotoRoute(page, `/intelligence/${name}`)
    await expect(page.getByText('Traffic inspection is turned off').first()).toBeVisible()
  }
  await gotoRoute(page, '/intelligence/coverage')
  await expect(page.locator('.ant-table-tbody > tr.ant-table-row').first()).toBeVisible()
  await gotoRoute(page, '/intelligence/blocks')
  await expect(page.getByText('Observe mode')).toBeVisible()
  expect(errors).toEqual([])
})

test('the demo refuses to change traffic inspection', async ({ page, request }) => {
  test.skip(!await isDemoTarget(request), 'only the demo refuses it')
  await gotoRoute(page, '/intelligence/coverage')
  const headers = await authHeaders(page)
  for (const [path, data] of [
    ['/api/settings/inspect', { enabled: true }],
    ['/api/inspect/sites', { add: ['ojbk.me'] }],
    ['/api/inspect/blocks', { cidr: '198.51.100.7' }],
    ['/api/inspect/exceptions', { cidr: '198.51.100.7' }],
    ['/api/inspect/maintenance', {}],
  ] as const) {
    await expectDemoRefusal(await request.post(path, { headers, data }))
  }
  await expectDemoRefusal(await request.delete('/api/inspect/data', { headers }))
})
