import type { RouteRecordRaw } from 'vue-router'
import { SafetyCertificateOutlined } from '@antdv-next/icons'

export const certificatesRoutes: RouteRecordRaw[] = [
  {
    path: 'certificates',
    name: 'Certificates',
    component: () => import('@/layouts/BaseRouterView.vue'),
    meta: {
      name: () => $gettext('Certificates'),
      icon: SafetyCertificateOutlined,
    },
    children: [
      {
        path: '',
        name: 'Certificates Home',
        component: () => import('@/views/certificate/index.vue'),
        meta: {
          name: () => $gettext('Certificates'),
          hiddenInSidebar: true,
        },
      },
      {
        path: 'acme_users',
        name: 'ACME User',
        component: () => import('@/views/certificate/ACMEUser.vue'),
        meta: {
          name: () => $gettext('ACME User'),
        },
      },
      {
        path: 'list',
        name: 'Certificates List',
        component: () => import('@/views/certificate/CertificateList/Certificate.vue'),
        meta: {
          name: () => $gettext('Certificates List'),
        },
      },
      {
        path: 'deploy_targets',
        name: 'Deploy Targets',
        component: () => import('@/views/certificate/DeployTargets.vue'),
        meta: {
          name: () => $gettext('Deploy Targets'),
        },
      },
      {
        path: ':id',
        name: 'Modify Certificate',
        component: () => import('@/views/certificate/CertificateEditor.vue'),
        meta: {
          disabledForReadOnly: true,
          name: () => $gettext('Modify Certificate'),
          hiddenInSidebar: true,
          lastRouteName: 'Certificates List',
        },
      },
      {
        path: 'import',
        name: 'Import Certificate',
        component: () => import('@/views/certificate/CertificateEditor.vue'),
        meta: {
          adminOnly: true,
          name: () => $gettext('Import Certificate'),
          hiddenInSidebar: true,
          lastRouteName: 'Certificates List',
        },
      },
    ],
  },
]
