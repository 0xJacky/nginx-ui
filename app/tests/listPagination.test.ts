import { afterAll, beforeEach, expect, mock, test } from 'bun:test'

const requests: { url: string, params: Record<string, number> }[] = []
const records = Array.from({ length: 250 }, (_, i) => String(i))

mock.module('@uozi-admin/request', () => ({
  http: {
    get: async (url: string, config: { params: Record<string, number> }) => {
      requests.push({ url, params: config.params })
      return {
        data: records.slice(0, config.params.per_page ?? 50),
        pagination: { total: records.length },
      }
    },
  },
  extendCurdApi: (_: unknown, extra: object) => extra,
  useCurdApi: () => ({}),
}))
afterAll(() => mock.restore())
beforeEach(() => {
  requests.length = 0
})

test('the DDNS dialog gets the records behind the first page', async () => {
  const { dnsApi } = await import('../src/api/dns')
  const { data } = await dnsApi.listAllRecords(1)
  expect(data).toHaveLength(250)
})

test('external notifiers are requested with the page size parameter the server reads', async () => {
  const { listExternalNotifies } = await import('../src/api/external_notify')
  await listExternalNotifies()
  expect(requests[0].params).toHaveProperty('page_size')
})
