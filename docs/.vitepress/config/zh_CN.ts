import { LocaleSpecificConfig, DefaultTheme } from 'vitepress'
import { pluginNav, pluginSidebar } from './plugin'
import { demoUrl, editLinkPattern } from './common'

export const zhCNConfig: LocaleSpecificConfig<DefaultTheme.Config> = {
  themeConfig: {
    nav: [
      { text: '首页', link: '/zh_CN/' },
      { text: '手册', link: '/zh_CN/guide/about' },
      pluginNav('zh_CN'),
      { text: '赞助', link: '/zh_CN/sponsor' },
      { text: '演示', link: demoUrl }
    ],

    editLink: {
      text: '编辑此页',
      pattern: editLinkPattern
    },

    sidebar: {
      ...pluginSidebar('zh_CN'),
      '/zh_CN/guide/': [
        {
          text: '介绍',
          collapsed: false,
          items: [
            { text: '何为 Nginx UI?', link: '/zh_CN/guide/about' },
            { text: '即刻开始', link: '/zh_CN/guide/getting-started' },
            { text: '使用 Homebrew 安装', link: '/zh_CN/guide/install-homebrew' },
            { text: '使用 Winget 安装', link: '/zh_CN/guide/install-winget' },
            { text: '安装脚本', link: '/zh_CN/guide/install-script-linux' },
            { text: '升级到 v3', link: '/zh_CN/guide/upgrade-v3' },
            { text: '证书迁移指南', link: '/zh_CN/guide/cert-migration' }
          ]
        },
        {
          text: '部署指南',
          collapsed: false,
          items: [
            { text: '在 Docker 中管理宿主机 Nginx', link: '/zh_CN/guide/manage-host-nginx-from-docker' },
            { text: '使用集群节点管理多主机 Nginx', link: '/zh_CN/guide/manage-multi-host-nginx-with-cluster' }
          ]
        },
        {
          text: '开发',
          collapsed: false,
          items: [
            { text: '开发容器', link: '/zh_CN/guide/devcontainer' },
            { text: '构建', link: '/zh_CN/guide/build' },
            { text: '项目结构', link: '/zh_CN/guide/project-structure' },
            { text: '配置模板', link: '/zh_CN/guide/nginx-ui-template' },
            { text: '片段', link: '/zh_CN/guide/snippets' },
            { text: '开发翻译', link: '/zh_CN/guide/dev-translate' },
            { text: '贡献代码', link: '/zh_CN/guide/contributing' }
          ]
        },
        {
          text: 'MCP',
          collapsed: false,
          items: [
            { text: '概述', link: '/zh_CN/guide/mcp' },
            { text: '配置文件管理', link: '/zh_CN/guide/mcp-config' },
            { text: 'Nginx 服务管理', link: '/zh_CN/guide/mcp-nginx' },
            { text: '流量检测', link: '/zh_CN/guide/mcp-inspect' },
          ]
        },
        {
          text: '自动化',
          collapsed: false,
          items: [
            { text: '上游组', link: '/zh_CN/guide/upstreams' },
            { text: 'Ingress API', link: '/zh_CN/guide/ingress' },
            { text: '保护站点', link: '/zh_CN/guide/protect-sites' },
          ]
        },
        {
          text: '配置',
          collapsed: false,
          items: [
            { text: 'App', link: '/zh_CN/guide/config-app' },
            { text: 'Auth', link: '/zh_CN/guide/config-auth' },
            { text: 'Backup', link: '/zh_CN/guide/config-backup' },
            { text: 'Casdoor', link: '/zh_CN/guide/config-casdoor' },
            { text: 'Cert', link: '/zh_CN/guide/config-cert' },
            { text: 'Cluster', link: '/zh_CN/guide/config-cluster' },
            { text: 'Crypto', link: '/zh_CN/guide/config-crypto' },
            { text: 'Database', link: '/zh_CN/guide/config-database' },
            { text: 'Http', link: '/zh_CN/guide/config-http' },
            { text: 'Inspect', link: '/zh_CN/guide/config-inspect' },
            { text: 'Logrotate', link: '/zh_CN/guide/config-logrotate' },
            { text: 'Nginx', link: '/zh_CN/guide/config-nginx' },
            { text: 'Nginx Log', link: '/zh_CN/guide/config-nginx-log' },
            { text: 'Node', link: '/zh_CN/guide/config-node' },
            { text: 'Open AI', link: '/zh_CN/guide/config-openai' },
            { text: 'Plugin', link: '/zh_CN/guide/config-plugin' },
            { text: 'Server', link: '/zh_CN/guide/config-server' },
            { text: 'Site Check', link: '/zh_CN/guide/config-sitecheck' },
            { text: 'Terminal', link: '/zh_CN/guide/config-terminal' },
            { text: 'Webauthn', link: '/zh_CN/guide/config-webauthn' }
          ]
        },
        {
          text: '环境变量',
          collapsed: false,
          items: [
            { text: '参考手册', link: '/zh_CN/guide/env' },
          ]
        },
        {
          text: '附录',
          collapsed: false,
          items: [
            { text: 'Docker WebSocket 修复', link: '/zh_CN/guide/docker-websocket-fix' },
            { text: 'Nginx 代理示例', link: '/zh_CN/guide/nginx-proxy-example' },
            { text: '重置密码', link: '/zh_CN/guide/reset-password' },
            { text: '开源协议', link: '/zh_CN/guide/license' }
          ]
        }
      ]
    },

    docFooter: {
      prev: '上一页',
      next: '下一页'
    },
    returnToTopLabel: '返回顶部',
    outline: {
      label: '导航栏'
    },
    darkModeSwitchLabel: '外观',
    sidebarMenuLabel: '归档',
    lastUpdated: {
      text: '更新于'
    },
    search: {
      provider: 'local',
      options: {
        locales: {
          zh_CN: {
            translations: {
              button: {
                buttonText: '搜索文档',
                buttonAriaLabel: '搜索文档'
              },
              modal: {
                noResultsText: '无法找到相关结果',
                resetButtonTitle: '清除查询条件',
                footer: {
                  selectText: '选择',
                  navigateText: '切换',
                  closeText: '关闭'
                }
              }
            }
          }
        }
      }
    }
  }
}
