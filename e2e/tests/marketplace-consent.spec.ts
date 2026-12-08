import type { APIRequestContext, Page } from '@playwright/test'
import { expect, test } from '@playwright/test'
import { authHeaders, gotoRoute, isDemoTarget } from './helpers'

// The marketplace disclosure. What a target shows depends on how it answers:
//
// - The demo is neither asked nor shown a notice, since it refuses every write.
// - A writable container started with NGINX_UI_NODE_DEMO=false runs the seeded
//   demo database, so it counts as an installation from before the disclosure
//   and shows the notice once.
// - A writable container started with NGINX_UI_PLUGIN_MARKETPLACE_CONSENT=pending
//   as well stands in for a new installation and asks at sign-in. The prompt
//   cannot be closed, so only this spec runs against such a container.
//
// Each spec reads the state first and skips itself with the reason when the
// target is in another one. None of them allows the requests, so the suite
// never depends on the real catalog.

interface ConsentStatus {
  state: string
  enabled: boolean
  allowed: boolean
  prompt: boolean
  notice: boolean
}

async function consentStatus(page: Page): Promise<ConsentStatus> {
  const response = await page.request.get('/api/plugins/marketplace/consent', { headers: await authHeaders(page) })
  expect(response.ok(), await response.text()).toBe(true)
  return await response.json() as ConsentStatus
}

async function catalogCode(page: Page, request: APIRequestContext): Promise<number | undefined> {
  const response = await request.get('/api/plugins/marketplace', { headers: await authHeaders(page) })
  if (response.ok())
    return undefined
  return (await response.json() as { code?: number }).code
}

test('the demo is neither asked nor shown the notice', async ({ page, request }) => {
  test.skip(!await isDemoTarget(request), 'only the demo skips the disclosure')

  await gotoRoute(page, '/dashboard')
  const status = await consentStatus(page)
  expect(status.prompt).toBe(false)
  expect(status.notice).toBe(false)
  expect(status.allowed).toBe(true)

  await expect(page.getByRole('main').first()).toBeVisible()
  await expect(page.getByTestId('marketplace-consent')).toHaveCount(0)
  await expect(page.getByTestId('marketplace-notice')).toHaveCount(0)

  // Nobody answers for the demo.
  const refused = await request.post('/api/plugins/marketplace/consent', {
    headers: await authHeaders(page),
    data: { decision: 'decline' },
  })
  expect(refused.ok()).toBe(false)
  expect((await consentStatus(page)).allowed).toBe(true)
})

test('an installation from before the disclosure shows the notice once', async ({ page, request }) => {
  test.skip(await isDemoTarget(request), 'the demo shows no notice')
  await gotoRoute(page, '/dashboard')
  test.skip(!(await consentStatus(page)).notice, 'the notice of this target was already dismissed, or it is a new installation')

  const notice = page.getByTestId('marketplace-notice')
  await expect(notice).toBeVisible()
  await expect(notice).toContainText('plugins.nginxui.com')
  // An upgraded installation is not asked, and keeps sending its requests.
  await expect(page.getByTestId('marketplace-consent')).toHaveCount(0)
  expect((await consentStatus(page)).allowed).toBe(true)

  await notice.getByRole('button', { name: 'Got it', exact: true }).click()
  await expect(notice).toHaveCount(0)

  const status = await consentStatus(page)
  expect(status.state).toBe('acknowledged')
  expect(status.allowed).toBe(true)

  await page.reload()
  await expect(page.getByRole('main').first()).toBeVisible()
  await expect(page.getByTestId('marketplace-notice')).toHaveCount(0)
})

test('a new installation asks once and sends nothing until answered', async ({ page, request }) => {
  test.skip(await isDemoTarget(request), 'the demo is not asked')
  await gotoRoute(page, '/dashboard')
  test.skip(!(await consentStatus(page)).prompt, 'this target was already answered for; start one with NGINX_UI_PLUGIN_MARKETPLACE_CONSENT=pending')

  // The prompt names what is contacted and cannot be closed without an answer.
  const prompt = page.getByTestId('marketplace-consent')
  await expect(prompt).toBeVisible()
  await expect(prompt).toContainText('plugins.nginxui.com')
  await expect(prompt).toContainText('public IP address')
  await expect(page.locator('.ant-modal-close')).toHaveCount(0)
  await page.keyboard.press('Escape')
  await expect(prompt).toBeVisible()

  // Until then the node refuses to read the catalog: 55117 is
  // plugin.ErrMarketplaceConsentRequired.
  expect(await catalogCode(page, request)).toBe(55117)

  await page.getByTestId('marketplace-consent-decline').click()
  await expect(prompt).toBeHidden()

  const status = await consentStatus(page)
  expect(status.state).toBe('declined')
  expect(status.enabled).toBe(false)
  expect(status.allowed).toBe(false)
  expect(status.prompt).toBe(false)
  // 55101 is plugin.ErrMarketplaceDisabled: declining is the existing opt-out.
  expect(await catalogCode(page, request)).toBe(55101)

  // The prompt appears once.
  await page.reload()
  await expect(page.getByRole('main').first()).toBeVisible()
  await expect(page.getByTestId('marketplace-consent')).toBeHidden()

  // The marketplace says why it is empty instead of raising an error.
  await gotoRoute(page, '/system/plugins')
  await page.getByRole('tab', { name: 'Marketplace', exact: true }).click()
  await expect(page.getByTestId('marketplace-off')).toBeVisible()
  await expect(page.locator('.ant-message-error')).toHaveCount(0)

  // A settings save cannot allow the requests, whatever it sends: the answer
  // is only recorded through the consent endpoint.
  const save = await page.request.post('/api/settings/plugin', {
    headers: await authHeaders(page),
    data: { marketplace_enabled: true, marketplace_consent: 'accepted' },
  })
  expect(save.ok(), await save.text()).toBe(true)
  const afterSave = await consentStatus(page)
  expect(afterSave.state).toBe('declined')
  expect(afterSave.enabled).toBe(false)
  expect(afterSave.allowed).toBe(false)
  expect(await catalogCode(page, request)).toBe(55101)

  // The switch is read-only while the requests are declined; the choice is
  // changed in the disclosure, opened next to it.
  await page.goto('/#/preference?tab=plugin')
  const marketplaceSwitch = page.getByTestId('marketplace-switch')
  await expect(marketplaceSwitch).toBeDisabled()
  await expect(marketplaceSwitch).toHaveAttribute('aria-checked', 'false')
  const review = page.getByTestId('marketplace-consent-review')
  await expect(review).toBeVisible()
  await review.click()
  await expect(page.getByTestId('marketplace-consent')).toBeVisible()
  await expect(page.getByTestId('marketplace-consent-accept')).toBeVisible()
  await page.locator('.ant-modal-close').click()
  await expect(page.getByTestId('marketplace-consent')).toBeHidden()
  expect((await consentStatus(page)).state).toBe('declined')
})
