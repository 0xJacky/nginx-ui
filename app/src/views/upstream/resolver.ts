// The resolver directive needs an address; options such as valid=10s are not
// enough. The API checks the same.
export function hasResolverAddress(resolver?: string): boolean {
  return (resolver ?? '').split(/\s+/).some(token => token && !token.includes('='))
}
