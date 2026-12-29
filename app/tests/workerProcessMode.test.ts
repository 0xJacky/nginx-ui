import type { Component } from 'vue'
import { readFileSync } from 'node:fs'
import { compileScript, parse } from '@vue/compiler-sfc'
import { plugin, Transpiler } from 'bun'
import { expect, mock, test } from 'bun:test'
import * as vue from 'vue'

const empty = () => null
mock.module('../src/views/dashboard/components/ParamsOpt/SizeInput.vue', () => ({ default: empty }))
mock.module('../src/views/dashboard/components/ParamsOpt/TimeInput.vue', () => ({ default: empty }))

Object.assign(globalThis, { computed: vue.computed })

// Run the real component, compiled the way the build does it.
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

const PerformanceConfig: Component = (await import('../src/views/dashboard/components/ParamsOpt/PerformanceConfig.vue')).default

// A renderer without a DOM: the antdv-next components are replaced below.
const createNode = () => ({})
const { createApp } = vue.createRenderer<object, object>({
  createElement: createNode,
  createText: createNode,
  createComment: createNode,
  setText() {},
  setElementText() {},
  patchProp() {},
  parentNode: () => null,
  nextSibling: () => null,
  insert() {},
  remove() {},
})

interface Slots { [name: string]: (() => unknown) | undefined }
interface SwitchAttrs { 'checked': unknown, 'onUpdate:checked': (value: boolean) => void }

function mount(settings: Record<string, unknown>) {
  const model = vue.reactive(settings)
  const switches: SwitchAttrs[] = []
  const numbers: unknown[] = []
  const slotOnly = (_: unknown, { slots }: { slots: Slots }) => slots.default?.()
  const app = createApp({
    render: () => vue.h(PerformanceConfig, { modelValue: model }),
  })
  app.config.warnHandler = () => {}
  app.config.globalProperties.$gettext = (text: string) => text
  for (const name of ['AForm', 'AFormItem', 'ASpace'])
    app.component(name, slotOnly)
  app.component('ASwitch', (_: unknown, { attrs }: { attrs: object }) => {
    switches.push(attrs as SwitchAttrs)
    return null
  })
  app.component('AInputNumber', (_: unknown, { attrs }: { attrs: Record<string, unknown> }) => {
    numbers.push(attrs.value)
    return null
  })
  app.mount({})
  // The switch of the worker processes is the first one of the form.
  return { model, workerSwitch: switches[0], numbers }
}

test('the worker process switch shows the mode of nginx.conf', () => {
  const manual = mount({ process_mode: 'manual', worker_processes: 4 })
  expect(manual.workerSwitch.checked).toBe(false)
  expect(manual.numbers).toContain(4)

  // The server resolves "auto" to the number of CPU cores.
  const auto = mount({ process_mode: 'auto', worker_processes: 8 })
  expect(auto.workerSwitch.checked).toBe(true)
  expect(auto.numbers).not.toContain(8)
})

test('the worker process switch changes the mode that is saved', () => {
  const { model, workerSwitch } = mount({ process_mode: 'auto', worker_processes: 8 })
  workerSwitch['onUpdate:checked'](false)
  expect(model).toMatchObject({ process_mode: 'manual', worker_processes: 8 })
  workerSwitch['onUpdate:checked'](true)
  expect(model.process_mode).toBe('auto')
})
