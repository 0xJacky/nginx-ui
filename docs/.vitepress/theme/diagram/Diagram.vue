<script setup lang="ts">
import type { DiagramLayout, Text } from './types'
import { useData } from 'vitepress'
import { computed, useId } from 'vue'
import { figures } from './figures'
import { nodeHeight, routeEdge } from './geometry'
import { iconPaths } from './icons'

const props = defineProps<{ name: string }>()

const { lang } = useData()
const id = useId()

const figure = computed(() => {
  const found = figures[props.name]
  if (!found)
    throw new Error(`There is no diagram named ${props.name}`)
  return found
})

function t(text: Text) {
  if (typeof text === 'string')
    return text
  return text[lang.value === 'zh-CN' ? 1 : lang.value === 'zh-TW' ? 2 : 0]
}

const variants = computed(() => (['wide', 'narrow'] as const).map((name) => {
  const layout: DiagramLayout = figure.value[name]
  return {
    name,
    layout,
    // Control lines come last, so they stay on top where lines meet.
    edges: layout.edges
      .map(edge => ({ kind: 'traffic' as const, ...edge, ...{ route: routeEdge(edge, layout) } }))
      .sort((a, b) => Number(a.kind === 'control') - Number(b.kind === 'control')),
  }
}))
</script>

<template>
  <figure class="diagram">
    <svg
      v-for="{ name: variant, layout, edges } in variants"
      :key="variant"
      :class="variant"
      :viewBox="`-1 -1 ${layout.width + 2} ${layout.height + 2}`"
      :style="{ maxWidth: `${layout.width}px` }"
      role="img"
      :aria-label="t(figure.description)"
    >
      <defs>
        <marker
          v-for="kind in ['traffic', 'control']"
          :id="`${id}-${variant}-${kind}`"
          :key="kind"
          class="arrow"
          :class="kind"
          viewBox="0 0 8 8"
          refX="6.5"
          refY="4"
          markerWidth="8"
          markerHeight="8"
          markerUnits="userSpaceOnUse"
          orient="auto-start-reverse"
        >
          <path d="M1.5 1L6.5 4L1.5 7" />
        </marker>
      </defs>

      <g v-for="(group, i) in layout.groups" :key="i" class="group" :class="{ nested: group.nested }">
        <rect :x="group.x" :y="group.y" :width="group.width" :height="group.height" rx="14" />
        <text :class="{ end: group.titleAtEnd }" :x="group.titleAtEnd ? group.x + group.width - 16 : group.x + 16" :y="group.y + 24">{{ t(group.title) }}</text>
      </g>

      <path
        v-for="(edge, i) in edges"
        :key="i"
        class="edge"
        :class="[edge.kind, { dashed: edge.dashed }]"
        :d="edge.route.path"
        :marker-end="`url(#${id}-${variant}-${edge.kind})`"
        :marker-start="edge.both ? `url(#${id}-${variant}-${edge.kind})` : undefined"
      />

      <g v-for="(node, key) in layout.nodes" :key="key" class="node" :class="node.icon" :transform="`translate(${node.x} ${node.y})`">
        <rect class="card" :width="node.width" :height="nodeHeight" rx="12" />
        <rect class="tile" x="12" y="12" width="32" height="32" rx="8" />
        <path class="icon" transform="translate(18 18) scale(.8334)" :d="iconPaths[node.icon]" />
        <text class="title" x="56" :y="node.detail ? 25 : 33">{{ t(node.title) }}</text>
        <text v-if="node.detail" class="detail" x="56" y="42">{{ t(node.detail) }}</text>
      </g>

      <template v-for="(edge, i) in edges" :key="i">
        <text v-if="edge.label" class="label" :class="edge.kind" :x="edge.route.label[0]" :y="edge.route.label[1]">{{ t(edge.label) }}</text>
      </template>
    </svg>
    <figcaption>{{ t(figure.caption) }}</figcaption>
  </figure>
</template>

<style scoped lang="less">
.diagram {
  --traffic: var(--vp-c-text-3);
  --control: #3682d8;
  --nginx: #15803d;
  --nginx-soft: rgba(22, 163, 74, 0.12);

  margin: 24px 0;
  padding: 28px 24px 18px;
  border: 1px solid var(--vp-c-divider);
  border-radius: 16px;

  .dark & {
    --control: #62a8f5;
    --nginx: #4ade80;
  }
}

svg {
  display: block;
  width: 100%;
  margin: 0 auto;
  overflow: visible;
  font-family: var(--vp-font-family-base);
}

.narrow {
  display: none;
}

@media (max-width: 639px) {
  .diagram {
    padding: 20px 16px 14px;
  }

  .wide {
    display: none;
  }

  .narrow {
    display: block;
  }
}

.group {
  rect {
    fill: var(--vp-c-bg-soft);
  }

  &.nested rect {
    fill: var(--vp-c-default-soft);
  }

  text {
    fill: var(--vp-c-text-2);
    font-size: 12px;
    font-weight: 600;

    &.end {
      text-anchor: end;
    }
  }
}

.card {
  fill: var(--vp-c-bg);
  stroke: var(--vp-c-divider);
  filter: drop-shadow(0 1px 2px rgba(0, 0, 0, 0.06));
}

.tile {
  fill: var(--vp-c-default-soft);
}

.icon {
  fill: none;
  stroke: var(--vp-c-text-2);
  stroke-width: 1.8;
  stroke-linecap: round;
  stroke-linejoin: round;
}

.title {
  fill: var(--vp-c-text-1);
  font-size: 14px;
  font-weight: 600;
}

.detail {
  fill: var(--vp-c-text-2);
  font-size: 12px;
}

// The background keeps its own color, with the accent laid over it.
.node.ui {
  .card {
    fill: color-mix(in srgb, var(--control) 7%, var(--vp-c-bg));
    stroke: var(--control);
  }

  .tile {
    fill: #3682d8;
  }

  .icon {
    stroke: #fff;
    stroke-width: 2.6;
  }
}

.node.nginx {
  .tile {
    fill: var(--nginx-soft);
  }

  .icon {
    stroke: var(--nginx);
  }
}

.edge {
  fill: none;
  stroke: var(--traffic);
  stroke-width: 1.5;

  &.control {
    stroke: var(--control);
  }

  &.dashed {
    stroke-dasharray: 4 4;
  }
}

.arrow path {
  fill: none;
  stroke: var(--traffic);
  stroke-width: 1.5;
  stroke-linecap: round;
  stroke-linejoin: round;
}

.arrow.control path {
  stroke: var(--control);
}

.label {
  fill: var(--vp-c-text-2);
  // The outline in the background color keeps the line from touching the letters.
  stroke: var(--vp-c-bg);
  stroke-width: 6px;
  stroke-linejoin: round;
  paint-order: stroke;
  font-size: 12px;
  font-weight: 500;
  text-anchor: middle;
  dominant-baseline: central;

  &.control {
    fill: var(--control);
  }
}

figcaption {
  margin-top: 18px;
  color: var(--vp-c-text-2);
  font-size: 13px;
  line-height: 20px;
  text-align: center;
  text-wrap: balance;
}
</style>
