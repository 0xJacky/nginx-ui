<script setup lang="ts">
import type { EntryItem } from '@/components/EntryGrid/types'
import { DashboardOutlined, DeploymentUnitOutlined, ProfileOutlined, SafetyOutlined, StopOutlined, TeamOutlined } from '@antdv-next/icons'
import EntryGrid from '@/components/EntryGrid/EntryGrid.vue'

const entries = computed<EntryItem[]>(() => [
  {
    title: $gettext('Overview'),
    description: $gettext('Traffic, errors, latency and findings over time, with the top hosts, paths, clients and countries. Click any value to drill in.'),
    path: '/intelligence/overview',
    icon: DashboardOutlined,
  },
  {
    title: $gettext('Events'),
    description: $gettext('Every inspected request with its headers, body, TLS and upstream timing, stored or live.'),
    path: '/intelligence/events',
    icon: ProfileOutlined,
  },
  {
    title: $gettext('Findings'),
    description: $gettext('Injection, traversal, probing, scanners, floods and the other detections, with their evidence.'),
    path: '/intelligence/findings',
    icon: SafetyOutlined,
  },
  {
    title: $gettext('Clients'),
    description: $gettext('Clients by risk score, what they triggered, and one click to block them.'),
    path: '/intelligence/clients',
    icon: TeamOutlined,
  },
  {
    title: $gettext('Coverage'),
    description: $gettext('Choose the sites and streams to inspect, without log files or indexing.'),
    path: '/intelligence/coverage',
    icon: DeploymentUnitOutlined,
  },
  {
    title: $gettext('Blocks'),
    description: $gettext('Addresses, networks and countries denied by nginx, by hand or automatically in the enforce mode.'),
    path: '/intelligence/blocks',
    icon: StopOutlined,
  },
])
</script>

<template>
  <EntryGrid :entries="entries" />
</template>
