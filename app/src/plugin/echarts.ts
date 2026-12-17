/**
 * ECharts as the host shares it with plugin bundles.
 *
 * The host draws its charts with the modular build of ECharts (`echarts/core`
 * plus the chart, component and renderer entry points) and `vue-echarts`, and
 * loads that code only when a page with a chart opens. Plugins get the same
 * module instances, limited to the charts and components the host registers
 * itself plus PieChart (see `echartsModules.ts`), so they never ship a second
 * copy, and the code still loads only when a plugin asks for it.
 */

export interface SharedEcharts {
  /** `echarts/core`: `use`, `init`, `registerMap`, `registerTheme`, `graphic`, ... */
  core: typeof import('echarts/core')
  /** The chart types the host uses, plus PieChart for plugins, to pass to `core.use`. */
  charts: typeof import('./echartsModules').charts
  /** The components the host uses, to pass to `core.use`. */
  components: typeof import('./echartsModules').components
  /** The renderers the host uses: `CanvasRenderer`. */
  renderers: typeof import('./echartsModules').renderers
  /**
   * `vue-echarts`: its default export is the `VChart` component. Marked as an
   * ES module, so a Rollup bundle with `interop: 'auto'` that maps
   * `import VChart from 'vue-echarts'` onto it reads `default` instead of
   * taking the whole object (Rolldown: see `importHostEcharts`).
   */
  vueEcharts: typeof import('vue-echarts') & { readonly __esModule: true }
}

export type ImportSharedEcharts = () => Promise<SharedEcharts>

export interface EchartsLoaderOptions {
  /** Imports the modules. The host passes dynamic imports, tests pass fakes. */
  importModules: ImportSharedEcharts
  /**
   * Called once the modules are loaded. The host publishes them on
   * `window.NginxUI.shared.echarts`, so a chunk that executes afterwards can
   * read them synchronously like the other shared libraries.
   */
  publish?: (modules: SharedEcharts) => void
}

/**
 * Returns a function that loads the shared ECharts modules on first call and
 * hands every later caller the same frozen object. A failed load is not
 * cached, so the next call tries again.
 */
export function createEchartsLoader(options: EchartsLoaderOptions): () => Promise<SharedEcharts> {
  let pending: Promise<SharedEcharts> | undefined

  return function loadEcharts() {
    if (!pending) {
      const load = options.importModules().then(modules => {
        // Module namespaces are already read-only; freezing the container
        // keeps a plugin from swapping an entry for everyone after it.
        const shared = Object.freeze({ ...modules })
        options.publish?.(shared)
        return shared
      })
      pending = load
      load.catch(() => {
        if (pending === load)
          pending = undefined
      })
    }

    return pending
  }
}

/**
 * Defines `loadEcharts` and `echarts` on the shared runtime. Both are
 * read-only, so a plugin cannot replace these members for the others;
 * `echarts` is undefined until `loadEcharts` resolved.
 */
export function defineEchartsMembers(target: object, importModules: ImportSharedEcharts) {
  let loaded: SharedEcharts | undefined

  Object.defineProperties(target, {
    loadEcharts: {
      enumerable: true,
      value: createEchartsLoader({
        importModules,
        publish: modules => {
          loaded = modules
        },
      }),
    },
    echarts: {
      enumerable: true,
      get: () => loaded,
    },
  })
}

/**
 * Dynamic imports, so the bundler keeps ECharts out of the entry chunk and
 * resolves them to the same modules the host charts use.
 */
export async function importHostEcharts(): Promise<SharedEcharts> {
  const [{ core, charts, components, renderers }, vueEcharts] = await Promise.all([
    import('./echartsModules'),
    import('vue-echarts'),
  ])

  return {
    core,
    charts,
    components,
    renderers,
    // A module namespace carries no `__esModule`. Without it the interop
    // helper of Rollup with `interop: 'auto'` hands a default import the
    // object itself instead of its `default`. Rolldown ignores the marker in
    // a `"type": "module"` package, so plugins built with it read `default`
    // explicitly (the SDK preset's `sharedEcharts` does), see the docs.
    vueEcharts: Object.freeze({ __esModule: true as const, ...vueEcharts }),
  }
}
