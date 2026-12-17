/**
 * The ECharts modules the host draws its own charts with, and only those.
 *
 * Every page with a chart imports `echarts/charts` and `echarts/components`.
 * Those entry points re-export the whole library, so whatever a module here
 * adds to the build also lands in the chunks of those host pages. Sharing
 * exactly what the host registers keeps them, and the binary, as they are.
 * `tests/plugin-shared-echarts.test.ts` checks this list against the imports
 * in `src`, so a chart the host starts or stops using is shared or dropped
 * together with it.
 */
import { BarChart, GaugeChart, LineChart, MapChart } from 'echarts/charts'
import { GridComponent, LegendComponent, TitleComponent, TooltipComponent, VisualMapComponent } from 'echarts/components'
import * as core from 'echarts/core'
import { CanvasRenderer } from 'echarts/renderers'

export { core }

export const charts = Object.freeze({
  BarChart,
  GaugeChart,
  LineChart,
  MapChart,
})

export const components = Object.freeze({
  GridComponent,
  LegendComponent,
  TitleComponent,
  TooltipComponent,
  VisualMapComponent,
})

export const renderers = Object.freeze({
  CanvasRenderer,
})
