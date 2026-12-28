export function preferredDnsPluginId(offers: { id: string }[], officialId: string): string | undefined {
  return (offers.find(entry => entry.id === officialId) ?? offers[0])?.id
}
