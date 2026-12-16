import type { Component } from 'vue'
import { readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'
import { compileScript, parse } from '@vue/compiler-sfc'
import { plugin, Transpiler } from 'bun'
import { beforeEach, describe, expect, mock, test } from 'bun:test'
import * as echarts from 'echarts/core'
import { computed, createRenderer, h, nextTick, reactive, ref } from 'vue'

interface FakeChart {
  setOption: ReturnType<typeof mock>
  dispose: ReturnType<typeof mock>
}

let charts: FakeChart[] = []
let observing = 0

function createFakeChart(): FakeChart {
  const chart = {
    setOption: mock(() => {}),
    dispose: mock(() => {}),
    resize() {},
    setTheme() {},
    hideLoading() {},
    getWidth: () => 300,
    getHeight: () => 200,
    getZr: () => ({
      resize() {},
    }),
    on() {},
    off() {},
  }
  charts.push(chart)
  return chart
}

const theme = ref('light')

mock.module('echarts/core', () => ({ ...echarts, init: createFakeChart }))
mock.module('@/pinia', () => ({
  useSettingsStore: () => ({}),
}))
mock.module('pinia', () => ({
  storeToRefs: () => ({ theme }),
}))

Object.assign(globalThis, {
  computed,
  $gettext: (message: string) => message,
  ResizeObserver: class {
    observe() { observing++ }
    disconnect() { observing-- }
  },
})

// Run the real components, compiled the way the build does it.
plugin({
  name: 'vue-sfc',
  setup(build) {
    build.onLoad({ filter: /\.vue$/ }, ({ path }) => {
      const { descriptor } = parse(readFileSync(path, 'utf8'), { filename: path })
      const { content } = compileScript(descriptor, { id: path, inlineTemplate: true })
      return {
        contents: new Transpiler({ loader: 'ts' }).transformSync(content),
        loader: 'js',
      }
    })
  },
})

interface FakeNode {
  parent: FakeNode | null
  children: FakeNode[]
  offsetWidth: number
  offsetHeight: number
}

function createNode(): FakeNode {
  return {
    parent: null,
    children: [],
    offsetWidth: 300,
    offsetHeight: 200,
  }
}

// A renderer without a DOM: the charts only need nodes that have a size.
const { createApp } = createRenderer<FakeNode, FakeNode>({
  createElement: createNode,
  createText: createNode,
  createComment: createNode,
  setText() {},
  setElementText() {},
  patchProp() {},
  parentNode: node => node.parent,
  nextSibling: node => node.parent?.children[node.parent.children.indexOf(node) + 1] ?? null,
  insert(node, parent, anchor) {
    node.parent = parent
    parent.children.splice(anchor
      ? parent.children.indexOf(anchor)
      : parent.children.length, 0, node)
  },
  remove(node) {
    node.parent?.children.splice(node.parent.children.indexOf(node), 1)
    node.parent = null
  },
})

async function load(path: string): Promise<Component> {
  return (await import(fileURLToPath(new URL(`../src/${path}`, import.meta.url)))).default
}

async function mount(component: Component, props: Record<string, unknown>) {
  const app = createApp({
    render: () => h(component, props),
  })
  app.config.warnHandler = () => {}
  // The card only passes its content through.
  app.component('ACard', (_: unknown, { slots }: { slots: Record<string, () => unknown> }) => slots.default())
  app.mount(createNode())
  await nextTick()
  await nextTick()
  return app
}

const dashboardData = {
  hourly_stats: [],
  daily_stats: [
    {
      date: '2026-12-16',
      pv: 2,
      uv: 1,
      timestamp: 0,
    },
  ],
}

const cases: [string, Record<string, unknown>][] = [
  [
    'components/Chart/AreaChart.vue',
    {
      series: [
        { name: 'Total', data: [] },
      ],
    },
  ],
  [
    'components/Chart/RadialBarChart.vue',
    {
      series: [40],
      centerText: '1 GiB',
      colors: '#36a3eb',
    },
  ],
  [
    'views/nginx_log/dashboard/components/HourlyChart.vue',
    { dashboardData, loading: false },
  ],
  [
    'views/nginx_log/dashboard/components/DailyTrendsChart.vue',
    { dashboardData, loading: false },
  ],
]

beforeEach(() => {
  charts = []
  observing = 0
  theme.value = 'light'
})

describe('chart lifecycle', () => {
  test.each(cases)('%s releases its chart and its observer on every unmount', async (path, props) => {
    const component = await load(path)

    for (let round = 1; round <= 3; round++) {
      const app = await mount(component, props)
      expect(charts).toHaveLength(round)
      expect(charts[round - 1].setOption).toHaveBeenCalled()
      expect(observing).toBe(1)

      app.unmount()
      await nextTick()
      expect(charts[round - 1].dispose).toHaveBeenCalledTimes(1)
      expect(observing).toBe(0)
    }
  })

  test('live samples and a theme switch update the same chart', async () => {
    const series = reactive([
      { name: 'Total', data: [] as { x: string, y: number }[] },
    ])
    const app = await mount(await load('components/Chart/AreaChart.vue'), { series })
    const [chart] = charts

    for (let index = 0; index < 5; index++) {
      const calls = chart.setOption.mock.calls.length
      series[0].data.push({
        x: new Date(index * 1000).toISOString(),
        y: index,
      })
      await nextTick()
      expect(chart.setOption).toHaveBeenCalledTimes(calls + 1)
    }
    expect(chart.setOption.mock.lastCall?.[0].series[0].data).toHaveLength(5)

    theme.value = 'dark'
    await nextTick()
    expect(chart.setOption.mock.lastCall?.[0].xAxis.axisLabel.color).toBe('#b4b4b4')

    expect(charts).toHaveLength(1)
    expect(chart.dispose).not.toHaveBeenCalled()
    app.unmount()
  })
})
