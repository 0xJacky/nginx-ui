import { expect, test } from 'bun:test'
import { hasResolverAddress } from '@/views/upstream/resolver'

test('a resolver needs an address, options alone are not enough', () => {
  for (const resolver of [
    undefined,
    '',
    '  ',
    'valid=10s',
    ' valid=10s ipv6=off ',
  ])
    expect(hasResolverAddress(resolver)).toBe(false)
  for (const resolver of ['127.0.0.11', ' 127.0.0.11 valid=10s ', 'valid=10s [2001:db8::1]:53'])
    expect(hasResolverAddress(resolver)).toBe(true)
})
