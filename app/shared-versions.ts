import { readFileSync } from 'node:fs'
import { fileURLToPath, URL } from 'node:url'

// Runtime libraries the host shares with plugin bundles through
// window.NginxUI.shared. Plugins declare the range they were built against in
// their manifest and the loader refuses a bundle that does not match.
// `echarts` and `vue-echarts` are loaded on demand with
// window.NginxUI.shared.loadEcharts, their versions are listed all the same.
export const SHARED_RUNTIME_PACKAGES = [
  'vue',
  'vue-router',
  'pinia',
  'antdv-next',
  '@vueuse/core',
  'echarts',
  'vue-echarts',
]

// The version a plugin is checked against is the one actually installed, not
// the lower bound declared in package.json, so a lockfile bump is visible to
// plugins without touching the manifest.
export function resolveSharedVersions(): Record<string, string> {
  const pkg = JSON.parse(readFileSync(fileURLToPath(new URL('./package.json', import.meta.url)), 'utf-8'))
  const dependencies: Record<string, string> = pkg.dependencies ?? {}

  return SHARED_RUNTIME_PACKAGES.reduce((acc, name) => {
    try {
      const installed = JSON.parse(readFileSync(fileURLToPath(new URL(`./node_modules/${name}/package.json`, import.meta.url)), 'utf-8'))
      if (typeof installed.version === 'string') {
        acc[name] = installed.version
        return acc
      }
    }
    catch {
      // Fall back to the declared range when the package is not installed.
    }

    const range = dependencies[name]
    if (typeof range === 'string')
      acc[name] = range.replace(/^[\^~]/, '')

    return acc
  }, {} as Record<string, string>)
}
