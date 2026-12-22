import type { RouteRecordRaw } from 'vue-router'
import { AppstoreOutlined, InfoCircleOutlined } from '@antdv-next/icons'
import { useSettingsStore } from '@/pinia'

export const systemRoutes: RouteRecordRaw[] = [
  {
    path: 'system',
    component: () => import('@/layouts/BaseRouterView.vue'),
    name: 'System',
    meta: {
      name: () => $gettext('System'),
      icon: InfoCircleOutlined,
    },
    children: [
      {
        path: '',
        name: 'System Home',
        component: () => import('@/views/system/index.vue'),
        meta: {
          name: () => $gettext('System'),
          hiddenInSidebar: true,
        },
      },
      {
        path: 'self_check',
        name: 'Self Check',
        component: () => import('@/views/system/SelfCheck.vue'),
        meta: {
          disabledForReadOnly: true,
          name: () => $gettext('Self Check'),
        },
      },
      {
        path: 'upgrade',
        name: 'Upgrade',
        component: () => import('@/views/system/Upgrade.vue'),
        meta: {
          adminOnly: true,
          name: () => $gettext('Upgrade'),
          hiddenInSidebar: (): boolean => {
            const settings = useSettingsStore()

            return settings.is_remote
          },
        },
      },
      {
        path: 'plugins',
        name: 'Plugins',
        component: () => import('@/views/system/plugins/Plugins.vue'),
        meta: {
          disabledForReadOnly: true,
          name: () => $gettext('Plugins'),
          icon: AppstoreOutlined,
        },
      },
      {
        path: 'about',
        name: 'About',
        component: () => import('@/views/system/About.vue'),
        meta: {
          name: () => $gettext('About'),
        },
      },
      {
        path: 'licenses',
        name: 'Licenses',
        component: () => import('@/views/system/Licenses.vue'),
        meta: {
          name: () => $gettext('Third-party Components'),
          hiddenInSidebar: true,
        },
      },
    ],
  },
]
