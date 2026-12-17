/**
 * The ECharts modules loadEcharts hands out: the ones the host draws its own
 * charts with, plus PieChart for plugins.
 *
 * Every page with a chart imports `echarts/charts` and `echarts/components`.
 * Those entry points re-export the whole library, so a module the host itself
 * uses costs nothing extra here. A module only plugins use is a different
 * matter: the bundler puts the code it shares with the host charts into the
 * chunks of those host pages. PieChart adds about 0.7 KiB gzip to them and
 * about 6 KiB gzip to the chunk loadEcharts imports, which is worth it because
 * plugin dashboards lean on pie and donut charts; add anything else only after
 * measuring the same way.
 * `tests/plugin-shared-echarts.test.ts` checks this list against the imports
 * in `src` plus the plugin-only additions, so a chart the host starts or stops
 * using is shared or dropped together with it.
 */
import { BarChart, GaugeChart, LineChart, MapChart, PieChart } from 'echarts/charts'
import { GridComponent, LegendComponent, TitleComponent, TooltipComponent, VisualMapComponent } from 'echarts/components'
import * as core from 'echarts/core'
import { CanvasRenderer } from 'echarts/renderers'

export { core }

export const charts = Object.freeze({
  BarChart,
  GaugeChart,
  LineChart,
  MapChart,
  PieChart,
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
