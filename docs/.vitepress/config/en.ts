import { LocaleSpecificConfig, DefaultTheme } from 'vitepress'
import { pluginNav, pluginSidebar } from './plugin'
import { demoUrl } from './common'

export const enConfig: LocaleSpecificConfig<DefaultTheme.Config> = {
  themeConfig: {
    nav: [
      { text: 'Home', link: '/' },
      { text: 'Guide', link: '/guide/about' },
      pluginNav('en'),
      { text: 'Sponsor', link: '/sponsor' },
      { text: 'Demo', link: demoUrl }
    ],

    sidebar: {
      ...pluginSidebar('en'),
      '/guide/': [
        {
          text: 'Introduction',
          collapsed: false,
          items: [
            { text: 'What is Nginx UI?', link: '/guide/about' },
            { text: 'Getting Started', link: '/guide/getting-started' },
            { text: 'Install with Homebrew', link: '/guide/install-homebrew' },
            { text: 'Install with Winget', link: '/guide/install-winget' },
            { text: 'Install Script', link: '/guide/install-script-linux' },
            { text: 'Install on Kubernetes', link: '/guide/install-kubernetes' },
            { text: 'Install on OpenWrt', link: '/guide/install-openwrt' },
            { text: 'Install on Unraid', link: '/guide/install-unraid' },
            { text: 'Upgrading to v3', link: '/guide/upgrade-v3' },
            { text: 'Certificate Migration Guide', link: '/guide/cert-migration' }
          ]
        },
        {
          text: 'Deployment',
          collapsed: false,
          items: [
            { text: 'Manage Host Nginx from Docker', link: '/guide/manage-host-nginx-from-docker' },
            { text: 'Manage Multi-Host Nginx with Cluster', link: '/guide/manage-multi-host-nginx-with-cluster' },
            { text: 'High Availability', link: '/guide/high-availability' }
          ]
        },
        {
          text: 'Development',
          collapsed: false,
          items: [
            { text: 'Devcontainer', link: '/guide/devcontainer' },
            { text: 'Build', link: '/guide/build' },
            { text: 'Project Structure', link: '/guide/project-structure' },
            { text: 'Config Template', link: '/guide/nginx-ui-template' },
            { text: 'Snippets', link: '/guide/snippets' },
            { text: 'Password Files', link: '/guide/basic-auth' },
            { text: 'Translation', link: '/guide/dev-translate' },
            { text: 'Contributing', link: '/guide/contributing' }
          ]
        },
        {
          text: 'MCP',
          collapsed: false,
          items: [
            { text: 'Overview', link: '/guide/mcp' },
            { text: 'Configuration Management', link: '/guide/mcp-config' },
            { text: 'Nginx Service Management', link: '/guide/mcp-nginx' },
            { text: 'Certificate Management', link: '/guide/mcp-certificate' },
            { text: 'Upstream Status', link: '/guide/mcp-upstream' },
            { text: 'Traffic Inspection', link: '/guide/mcp-inspect' },
          ]
        },
        {
          text: 'Automation',
          collapsed: false,
          items: [
            { text: 'Command Line Interface', link: '/guide/cli' },
            { text: 'User Roles', link: '/guide/user-roles' },
            { text: 'LDAP and Active Directory', link: '/guide/ldap-through-oidc' },
            { text: 'MFA Policy and Recovery', link: '/guide/mfa' },
            { text: 'Upstream Groups', link: '/guide/upstreams' },
            { text: 'Ingress API', link: '/guide/ingress' },
            { text: 'Protect Sites', link: '/guide/protect-sites' },
            { text: 'Access Lists', link: '/guide/access-lists' },
          ]
        },
        {
          text: 'Configuration',
          collapsed: false,
          items: [
            { text: 'Analytic', link: '/guide/config-analytic' },
            { text: 'App', link: '/guide/config-app' },
            { text: 'Auth', link: '/guide/config-auth' },
            { text: 'Backup', link: '/guide/config-backup' },
            { text: 'Casdoor', link: '/guide/config-casdoor' },
            { text: 'Cert', link: '/guide/config-cert' },
            { text: 'Cluster', link: '/guide/config-cluster' },
            { text: 'Crypto', link: '/guide/config-crypto' },
            { text: 'Database', link: '/guide/config-database' },
            { text: 'Http', link: '/guide/config-http' },
            { text: 'Inspect', link: '/guide/config-inspect' },
            { text: 'Logrotate', link: '/guide/config-logrotate' },
            { text: 'Nginx', link: '/guide/config-nginx' },
            { text: 'Nginx Log', link: '/guide/config-nginx-log' },
            { text: 'Node', link: '/guide/config-node' },
            { text: 'Open ID Connect (OIDC)', link: '/guide/config-oidc' },
            { text: 'Open AI', link: '/guide/config-openai' },
            { text: 'Plugin', link: '/guide/config-plugin' },
            { text: 'Server', link: '/guide/config-server' },
            { text: 'Site Check', link: '/guide/config-sitecheck' },
            { text: 'Terminal', link: '/guide/config-terminal' },
            { text: 'Webauthn', link: '/guide/config-webauthn' }
          ]
        },
        {
          text: 'Environment Variables',
          collapsed: false,
          items: [
            { text: 'Reference', link: '/guide/env' },
          ]
        },
        {
          text: 'Appendix',
          collapsed: false,
          items: [
            { text: 'Docker WebSocket Fix', link: '/guide/docker-websocket-fix' },
            { text: 'Nginx Proxy Example', link: '/guide/nginx-proxy-example' },
            { text: 'Reset Password', link: '/guide/reset-password' },
            { text: 'License', link: '/guide/license' }
          ]
        }
      ]
    }
  }
}
