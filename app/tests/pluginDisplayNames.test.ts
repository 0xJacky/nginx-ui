import { describe, expect, test } from 'bun:test'
import { ref } from 'vue'

// The app auto-imports Vue's ref for these modules, so the test provides it too.
const translations: Record<string, string> = {
  'Consul catalog': 'Consul 目录',
  'MyChat': '我的聊天',
  'Remote archive': '远程归档',
  'TCP banner': 'TCP 横幅',
}

function fakeGettext(text: string): string {
  return translations[text] ?? text
}

Object.assign(globalThis, {
  $gettext: fakeGettext,
  ref,
})

const { blocklistKindLabel, blocklistKinds } = await import('../src/views/security/blocklists')
const { deployKindLabel, deployKinds } = await import('../src/views/certificate/deployTargets')
const { discoveryProviderLabel, discoveryProviders } = await import('../src/views/upstream/discovery')
const { pluginBackends, storageTypeLabel } = await import('../src/views/backup/AutoBackup/pluginStorage')

describe('capability entry display names', () => {
  test('translate the names a plugin declared', () => {
    deployKinds.value = [
      { kind: 'plugin:target', name: 'Remote archive', fields: [] } as never,
    ]
    blocklistKinds.value = [
      { kind: 'plugin:list', name: 'Remote archive', fields: [] } as never,
    ]
    discoveryProviders.value = [
      { kind: 'plugin:consul', name: 'Consul catalog', fields: [] } as never,
    ]
    pluginBackends.value = [
      { type: 'plugin:archive', name: 'Remote archive', fields: [] } as never,
    ]

    expect(deployKindLabel('plugin:target')).toBe('远程归档')
    expect(blocklistKindLabel('plugin:list')).toBe('远程归档')
    expect(discoveryProviderLabel('plugin:consul')).toBe('Consul 目录')
    expect(storageTypeLabel('plugin:archive')).toBe('远程归档')
  })

  test('keep the stored code for a plugin that is not loaded', () => {
    expect(deployKindLabel('plugin:gone')).toBe('plugin:gone')
    expect(blocklistKindLabel('plugin:gone')).toBe('plugin:gone')
    expect(discoveryProviderLabel('plugin:gone')).toBe('plugin:gone')
    expect(storageTypeLabel('plugin:gone')).toBe('plugin:gone')
    expect(deployKindLabel(undefined)).toBe('')
  })

  test('show the English name when no translation is registered', () => {
    deployKinds.value = [
      { kind: 'plugin:chat', name: 'MyChat', fields: [] } as never,
    ]
    pluginBackends.value = [
      { type: 'plugin:banner', name: 'TCP banner', fields: [] } as never,
    ]

    expect(deployKindLabel('plugin:chat')).toBe('我的聊天')
    expect(storageTypeLabel('plugin:banner')).toBe('TCP 横幅')

    deployKinds.value = [
      { kind: 'plugin:plain', name: 'Plain target', fields: [] } as never,
    ]
    expect(deployKindLabel('plugin:plain')).toBe('Plain target')
  })

  test('keep the names of the built-in storage types', () => {
    expect(storageTypeLabel('local')).toBe('Local')
    expect(storageTypeLabel('s3')).toBe('S3')
    expect(storageTypeLabel(undefined)).toBe('')
  })
})
