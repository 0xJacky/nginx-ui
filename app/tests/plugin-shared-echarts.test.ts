import type { SharedEcharts } from '../src/plugin/echarts'
import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { describe, expect, test } from 'bun:test'
import * as hostCharts from 'echarts/charts'
import * as hostComponents from 'echarts/components'
import * as hostCore from 'echarts/core'
import * as hostRenderers from 'echarts/renderers'
import VChart from 'vue-echarts'
import { resolveSharedVersions, SHARED_RUNTIME_PACKAGES } from '../shared-versions'
import { createEchartsLoader, defineEchartsMembers, importHostEcharts } from '../src/plugin/echarts'
import { unmetSharedRange } from '../src/plugin/semver'

function installedVersion(name: string): string {
  return JSON.parse(readFileSync(new URL(`../node_modules/${name}/package.json`, import.meta.url), 'utf-8')).version
}

describe('shared runtime versions', () => {
  const versions = resolveSharedVersions()

  test('report the installed echarts and vue-echarts', () => {
    expect(SHARED_RUNTIME_PACKAGES).toContain('echarts')
    expect(SHARED_RUNTIME_PACKAGES).toContain('vue-echarts')
    expect(versions.echarts).toBe(installedVersion('echarts'))
    expect(versions['vue-echarts']).toBe(installedVersion('vue-echarts'))
  })

  test('accept a bundle built against the shared echarts major', () => {
    const major = Number(versions.echarts.split('.')[0])
    expect(unmetSharedRange({ echarts: `>=${major}.0.0 <${major + 1}` }, versions)).toBe('')
    expect(unmetSharedRange({ 'echarts': `^${versions.echarts}`, 'vue-echarts': `^${versions['vue-echarts']}` }, versions)).toBe('')
  })

  test('reject a range the shared echarts does not satisfy', () => {
    const major = Number(versions.echarts.split('.')[0])
    expect(unmetSharedRange({ echarts: `>=${major + 1}.0.0` }, versions))
      .toBe(`echarts@${versions.echarts} does not satisfy >=${major + 1}.0.0`)
    expect(unmetSharedRange({ echarts: '^5.6.0' }, versions)).toContain('does not satisfy')
  })

  test('reject echarts on a host that does not share it', () => {
    const { echarts: _echarts, ...olderHost } = versions
    expect(unmetSharedRange({ echarts: '>=6.0.0 <7' }, olderHost)).toBe('echarts is not part of the shared runtime')
  })

  test('never reads inherited properties as a shared library', () => {
    expect(unmetSharedRange({ constructor: '*' }, versions)).toBe('constructor is not part of the shared runtime')
  })
})

describe('loadEcharts', () => {
  test('hands a plugin the module instances the host charts use', async () => {
    const shared: { echarts?: SharedEcharts } = {}
    const loadEcharts = createEchartsLoader({
      importModules: importHostEcharts,
      publish: modules => {
        shared.echarts = modules
      },
    })

    const modules = await loadEcharts()

    // The same modules the host components import, not a second copy.
    expect(modules.core).toBe(hostCore)
    expect(modules.core.init).toBe(hostCore.init)
    expect(modules.charts.LineChart).toBe(hostCharts.LineChart)
    expect(modules.components.TooltipComponent).toBe(hostComponents.TooltipComponent)
    expect(modules.renderers.CanvasRenderer).toBe(hostRenderers.CanvasRenderer)
    expect(modules.vueEcharts.default).toBe(VChart)
    // Interop helpers read a default import from `default` only when the
    // external says it is an ES module.
    expect(modules.vueEcharts.__esModule).toBe(true)

    // A chunk that runs afterwards reads the same object synchronously, the
    // way an IIFE maps its externals onto window.NginxUI.shared.
    expect(shared.echarts).toBe(modules)
    expect(await loadEcharts()).toBe(modules)
  })

  test('is published read-only on the shared runtime', async () => {
    const shared: { loadEcharts?: () => Promise<SharedEcharts>, echarts?: SharedEcharts } = {}
    defineEchartsMembers(shared, importHostEcharts)

    expect(shared.echarts).toBeUndefined()
    const modules = await shared.loadEcharts!()
    expect(shared.echarts).toBe(modules)
    expect(modules.core).toBe(hostCore)

    // Test files are modules, so writing a read-only property throws.
    expect(() => {
      shared.loadEcharts = async () => ({}) as SharedEcharts
    }).toThrow()
    expect(() => {
      shared.echarts = {} as SharedEcharts
    }).toThrow()
    expect(shared.echarts).toBe(modules)
  })

  test('imports once and freezes what it hands out', async () => {
    let imports = 0
    const loadEcharts = createEchartsLoader({
      importModules: async () => {
        imports++
        return { core: hostCore } as unknown as SharedEcharts
      },
    })

    const [first, second] = await Promise.all([
      loadEcharts(),
      loadEcharts(),
    ])
    expect(first).toBe(second)
    expect(imports).toBe(1)
    expect(Object.isFrozen(first)).toBe(true)
    expect(() => {
      (first as { core: unknown }).core = {}
    }).toThrow()
  })

  test('tries again after a failed import', async () => {
    let attempts = 0
    const published: SharedEcharts[] = []
    const loadEcharts = createEchartsLoader({
      importModules: async () => {
        attempts++
        if (attempts === 1)
          throw new Error('offline')
        return { core: hostCore } as unknown as SharedEcharts
      },
      publish: modules => published.push(modules),
    })

    await expect(loadEcharts()).rejects.toThrow('offline')
    expect(published).toHaveLength(0)

    const modules = await loadEcharts()
    expect(modules.core).toBe(hostCore)
    expect(published).toEqual([modules])
    expect(attempts).toBe(2)
  })
})

/** Names a file in `src` imports from an `echarts/<entry>` entry point. */
function hostImports(entry: string): string[] {
  const root = fileURLToPath(new URL('../src', import.meta.url))
  const pattern = new RegExp(`import \\{([^}]*)\\} from 'echarts/${entry}'`, 'g')
  const names = new Set<string>()

  for (const file of readdirSync(root, { recursive: true }) as string[]) {
    if (!/\.(?:tsx?|vue)$/.test(file) || file.startsWith(join('plugin', 'echartsModules')))
      continue
    const source = readFileSync(join(root, file), 'utf-8')
    // A namespace import would pull the whole entry point into host pages.
    expect(source).not.toMatch(new RegExp(`import \\* as \\w+ from 'echarts/${entry}'`))
    for (const match of source.matchAll(pattern)) {
      for (const name of match[1].split(','))
        names.add(name.trim())
    }
  }

  names.delete('')
  return [...names].sort()
}

/**
 * Shared for plugins although the host draws none of them. Each one adds its
 * code to the chunks of the host pages with a chart, see echartsModules.ts.
 */
const PLUGIN_ONLY_CHARTS = ['PieChart']

describe('shared ECharts modules', () => {
  // Sharing a module the host does not use adds code to the chunks of every
  // host page with a chart, see echartsModules.ts, so only the measured
  // plugin-only charts may go beyond the host imports.
  test('are exactly the charts, components and renderers the host uses, plus the plugin-only charts', async () => {
    const modules = await importHostEcharts()

    expect(Object.keys(modules.charts).sort()).toEqual([
      ...hostImports('charts'),
      ...PLUGIN_ONLY_CHARTS,
    ].sort())
    expect(Object.keys(modules.components).sort()).toEqual(hostImports('components'))
    expect(Object.keys(modules.renderers).sort()).toEqual(hostImports('renderers'))
    expect(hostImports('features')).toEqual([])
  })

  test('list a plugin-only chart only while the host does not use it', () => {
    // Once the host imports one itself, it moves from the plugin-only list to
    // the host imports and the size note in echartsModules.ts no longer holds.
    expect(hostImports('charts').filter(name => PLUGIN_ONLY_CHARTS.includes(name))).toEqual([])
  })

  test('share the host instance of a plugin-only chart', async () => {
    const modules = await importHostEcharts()

    for (const name of PLUGIN_ONLY_CHARTS) {
      const chart = modules.charts[name as keyof typeof modules.charts]
      expect(chart).toBeDefined()
      expect(chart).toBe(hostCharts[name as keyof typeof hostCharts])
    }
  })

  test('are frozen, so a plugin cannot replace an entry for the others', async () => {
    const modules = await importHostEcharts()

    expect(Object.isFrozen(modules.charts)).toBe(true)
    expect(Object.isFrozen(modules.components)).toBe(true)
    expect(Object.isFrozen(modules.renderers)).toBe(true)
    expect(Object.isFrozen(modules.vueEcharts)).toBe(true)
  })
})
