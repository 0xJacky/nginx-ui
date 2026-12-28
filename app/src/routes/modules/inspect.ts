import type { RouteRecordRaw } from 'vue-router'
import { RadarChartOutlined } from '@antdv-next/icons'

export const inspectRoutes: RouteRecordRaw[] = [
  {
    path: 'intelligence',
    name: 'Intelligence',
    component: () => import('@/layouts/BaseRouterView.vue'),
    meta: {
      name: () => $gettext('Intelligence'),
      icon: RadarChartOutlined,
    },
    children: [
      {
        path: '',
        name: 'Intelligence Home',
        component: () => import('@/views/inspect/index.vue'),
        meta: {
          name: () => $gettext('Intelligence'),
          hiddenInSidebar: true,
        },
      },
      {
        path: 'overview',
        name: 'Intelligence Overview',
        component: () => import('@/views/inspect/InspectOverview.vue'),
        meta: {
          name: () => $gettext('Overview'),
        },
      },
      {
        path: 'traffic',
        name: 'Intelligence Traffic',
        component: () => import('@/views/inspect/InspectTraffic.vue'),
        meta: {
          name: () => $gettext('Traffic'),
        },
      },
      {
        path: 'events',
        name: 'Intelligence Events',
        component: () => import('@/views/inspect/InspectEvents.vue'),
        meta: {
          // Single requests need the write scope, as older log lines do.
          adminOnly: true,
          name: () => $gettext('Events'),
        },
      },
      {
        path: 'findings',
        name: 'Intelligence Findings',
        component: () => import('@/views/inspect/InspectFindings.vue'),
        meta: {
          adminOnly: true,
          name: () => $gettext('Findings'),
        },
      },
      {
        path: 'clients',
        name: 'Intelligence Clients',
        component: () => import('@/views/inspect/InspectClients.vue'),
        meta: {
          name: () => $gettext('Clients'),
        },
      },
      {
        path: 'coverage',
        name: 'Intelligence Coverage',
        component: () => import('@/views/inspect/InspectCoverage.vue'),
        meta: {
          name: () => $gettext('Coverage'),
        },
      },
      {
        path: 'blocks',
        name: 'Intelligence Blocks',
        component: () => import('@/views/inspect/InspectBlocks.vue'),
        meta: {
          name: () => $gettext('Blocks'),
        },
      },
    ],
  },
]
