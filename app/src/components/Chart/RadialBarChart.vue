<script setup lang="ts">
import type { Series } from '@/components/Chart/types'
import { GaugeChart } from 'echarts/charts'
import { use } from 'echarts/core'
import { CanvasRenderer } from 'echarts/renderers'
import VChart from 'vue-echarts'
import { buildRadialOption } from '@/components/Chart/options'

const props = defineProps<{
  series: Series[] | number[]
  centerText?: string
  colors?: string
  name?: string
  bottomText?: string
}>()

use([GaugeChart, CanvasRenderer])

const option = computed(() => buildRadialOption(Number(props.series[0]), props.colors))
</script>

<template>
  <div class="radial-bar-container">
    <div v-if="centerText" class="radial-bar">
      <VChart :option="option" autoresize />
      <span class="center-text">{{ centerText }}</span>
      <span class="name" :style="{ color: colors }">{{ name }}</span>
    </div>
    <p class="bottom-text">
      {{ bottomText }}
    </p>
  </div>
</template>

<style lang="less" scoped>
.radial-bar-container {
  display: flex;
  flex-direction: column;
  align-items: center;
  margin: 0 auto;

  .radial-bar {
    position: relative;
    width: 100%;
    height: 141px;
    // The ring is open at the bottom, pull the total closer to it.
    margin: -3px 0 -8px;
  }

  .center-text,
  .name {
    position: absolute;
    left: 0;
    right: 0;
    font-size: 14px;
    line-height: 16px;
    text-align: center;
    pointer-events: none;
  }

  .center-text {
    top: 62px;
  }

  .name {
    top: 94px;
    font-weight: 600;
  }

  .bottom-text {
    margin: 0;
    font-weight: 600;
    text-align: center;
  }
}
</style>
