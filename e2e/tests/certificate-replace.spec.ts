import type { Page } from '@playwright/test'
import { expect, test } from '@playwright/test'
import { authHeaders, gotoRoute, waitForApiResponse } from './helpers'

const domain = 'e2e-replace.cn'
const plainSite = 'e2e-replace-plain'
const strictSite = 'e2e-replace-strict'

interface CreatedCert {
  id: number
  ssl_certificate_path: string
  ssl_certificate_key_path: string
}

async function createCert(page: Page, name: string, keyType: string): Promise<CreatedCert> {
  const headers = await authHeaders(page)
  const response = await page.request.post('/api/self_signed_cert', {
    headers,
    data: { name, domains: [`*.${domain}`], key_type: keyType },
  })
  expect(response.ok(), await response.text()).toBe(true)
  return await response.json() as CreatedCert
}

function siteConfig(name: string, cert: CreatedCert, extra = '') {
  return `# ${name}: kept as it is
server {
    listen 127.0.0.1:18443 ssl;
    server_name ${name}.${domain};
${extra}    ssl_certificate     ${cert.ssl_certificate_path};
    ssl_certificate_key ${cert.ssl_certificate_key_path}; # key
}
`
}

async function fileContent(page: Page, name: string) {
  const response = await page.request.get(`/api/config?path=sites-available/${name}`, { headers: await authHeaders(page) })
  expect(response.ok(), await response.text()).toBe(true)
  return (await response.json() as { content: string }).content
}

async function openDialog(page: Page, cert: CreatedCert, certName: string) {
  await gotoRoute(page, '/certificates/list')
  await page.getByPlaceholder('Search by name or domain').fill(certName)
  const row = page.locator('.ant-table-row').filter({ hasText: certName })
  await expect(row).toHaveCount(1)
  await row.getByRole('button', { name: 'More actions' }).click()
  const listed = waitForApiResponse(page, `/api/certs/${cert.id}/replace_targets`, 'GET')
  await page.getByRole('menuitem', { name: 'Replace on sites/streams' }).click()
  expect((await listed).ok()).toBe(true)
  return page.getByRole('dialog', { name: 'Replace on sites/streams' })
}

test('a certificate is replaced on several sites, or on none when nginx -t fails', async ({ page }) => {
  await gotoRoute(page, '/')
  const headers = await authHeaders(page)
  const certs: CreatedCert[] = []

  try {
    const old = await createCert(page, 'e2e-replace-old', '4096')
    certs.push(old)
    // Too weak for the security level of the strict site, which nginx -t reports.
    const weak = await createCert(page, 'e2e-replace-weak', '2048')
    certs.push(weak)
    const next = await createCert(page, 'e2e-replace-next', 'P384')
    certs.push(next)

    const before = {
      [plainSite]: siteConfig(plainSite, old),
      [strictSite]: siteConfig(strictSite, old, '    ssl_ciphers HIGH:@SECLEVEL=3;\n'),
    }
    for (const [name, content] of Object.entries(before)) {
      const saved = await page.request.post(`/api/sites/${name}`, { headers, data: { content, overwrite: true } })
      expect(saved.ok(), await saved.text()).toBe(true)
      const enabled = await page.request.post(`/api/sites/${name}/enable`, { headers })
      expect(enabled.ok(), await enabled.text()).toBe(true)
    }

    let dialog = await openDialog(page, weak, 'e2e-replace-weak')
    for (const name of Object.keys(before))
      await dialog.getByRole('row').filter({ hasText: name }).getByRole('checkbox').check()
    await dialog.getByRole('button', { name: 'Review changes (2)' }).click()
    await expect(dialog).toContainText(`+ ssl_certificate ${weak.ssl_certificate_path};`)
    await dialog.getByRole('button', { name: 'Replace', exact: true }).click()
    await expect(dialog.getByRole('alert')).toContainText('ee key too small')
    for (const [name, content] of Object.entries(before))
      expect(await fileContent(page, name)).toBe(content)
    await dialog.getByRole('button', { name: 'Back' }).click()
    await dialog.getByRole('button', { name: 'Cancel' }).click()
    await expect(dialog).toBeHidden()

    dialog = await openDialog(page, next, 'e2e-replace-next')
    for (const name of Object.keys(before))
      await dialog.getByRole('row').filter({ hasText: name }).getByRole('checkbox').check()
    await dialog.getByRole('button', { name: 'Review changes (2)' }).click()
    await dialog.getByRole('button', { name: 'Replace', exact: true }).click()
    await expect(page.getByText('Certificate replaced in 2 sites and streams')).toBeVisible()
    await expect(dialog).toBeHidden()
    for (const [name, content] of Object.entries(before)) {
      expect(await fileContent(page, name)).toBe(content
        .replace(old.ssl_certificate_path, next.ssl_certificate_path)
        .replace(old.ssl_certificate_key_path, next.ssl_certificate_key_path))
    }
    // The list shows the new use right away.
    await expect(page.locator('.ant-table-row').filter({ hasText: 'e2e-replace-next' })).toContainText(plainSite)
  }
  finally {
    for (const name of [plainSite, strictSite]) {
      await page.request.post(`/api/sites/${name}/disable`, { headers })
      await page.request.delete(`/api/sites/${name}`, { headers })
    }
    for (const cert of certs)
      await page.request.delete(`/api/certs/${cert.id}`, { headers })
  }
})
