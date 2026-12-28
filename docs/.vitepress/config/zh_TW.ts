import { LocaleSpecificConfig, DefaultTheme } from 'vitepress'
import { pluginNav, pluginSidebar } from './plugin'
import { demoUrl, editLinkPattern } from './common'

export const zhTWConfig: LocaleSpecificConfig<DefaultTheme.Config> = {
  themeConfig: {
    nav: [
      { text: '首頁', link: '/zh_TW/' },
      { text: '手冊', link: '/zh_TW/guide/about' },
      pluginNav('zh_TW'),
      { text: '贊助', link: '/zh_TW/sponsor' },
      { text: '演示', link: demoUrl }
    ],

    editLink: {
      text: '編輯此頁',
      pattern: editLinkPattern
    },

    sidebar: {
      ...pluginSidebar('zh_TW'),
      '/zh_TW/guide/': [
        {
          text: '介紹',
          collapsed: false,
          items: [
            { text: '何為 Nginx UI?', link: '/zh_TW/guide/about' },
            { text: '即刻開始', link: '/zh_TW/guide/getting-started' },
            { text: '使用 Homebrew 安裝', link: '/zh_TW/guide/install-homebrew' },
            { text: '使用 Winget 安裝', link: '/zh_TW/guide/install-winget' },
            { text: '安裝指令碼', link: '/zh_TW/guide/install-script-linux' },
            { text: '升級到 v3', link: '/zh_TW/guide/upgrade-v3' },
            { text: '憑證遷移指南', link: '/zh_TW/guide/cert-migration' }
          ]
        },
        {
          text: '部署指南',
          collapsed: false,
          items: [
            { text: '在 Docker 中管理宿主機 Nginx', link: '/zh_TW/guide/manage-host-nginx-from-docker' },
            { text: '使用叢集節點管理多主機 Nginx', link: '/zh_TW/guide/manage-multi-host-nginx-with-cluster' }
          ]
        },
        {
          text: '開發',
          collapsed: false,
          items: [
            { text: '開發容器', link: '/zh_TW/guide/devcontainer' },
            { text: '構建', link: '/zh_TW/guide/build' },
            { text: '專案結構', link: '/zh_TW/guide/project-structure' },
            { text: '配置模板', link: '/zh_TW/guide/nginx-ui-template' },
            { text: '片段', link: '/zh_TW/guide/snippets' },
            { text: '開發翻譯', link: '/zh_TW/guide/dev-translate' },
            { text: '貢獻程式碼', link: '/zh_TW/guide/contributing' }
          ]
        },
        {
          text: 'MCP',
          collapsed: false,
          items: [
            { text: '概述', link: '/zh_TW/guide/mcp' },
            { text: '配置文件管理', link: '/zh_TW/guide/mcp-config' },
            { text: 'Nginx 服務管理', link: '/zh_TW/guide/mcp-nginx' },
            { text: '流量檢測', link: '/zh_TW/guide/mcp-inspect' },
          ]
        },
        {
          text: '自動化',
          collapsed: false,
          items: [
            { text: '上游群組', link: '/zh_TW/guide/upstreams' },
            { text: 'Ingress API', link: '/zh_TW/guide/ingress' },
            { text: '保護網站', link: '/zh_TW/guide/protect-sites' },
          ]
        },
        {
          text: '配置',
          collapsed: false,
          items: [
            { text: 'App', link: '/zh_TW/guide/config-app' },
            { text: 'Auth', link: '/zh_TW/guide/config-auth' },
            { text: 'Backup', link: '/zh_TW/guide/config-backup' },
            { text: 'Casdoor', link: '/zh_TW/guide/config-casdoor' },
            { text: 'Cert', link: '/zh_TW/guide/config-cert' },
            { text: 'Cluster', link: '/zh_TW/guide/config-cluster' },
            { text: 'Crypto', link: '/zh_TW/guide/config-crypto' },
            { text: 'Database', link: '/zh_TW/guide/config-database' },
            { text: 'Http', link: '/zh_TW/guide/config-http' },
            { text: 'Inspect', link: '/zh_TW/guide/config-inspect' },
            { text: 'Logrotate', link: '/zh_TW/guide/config-logrotate' },
            { text: 'Nginx', link: '/zh_TW/guide/config-nginx' },
            { text: 'Nginx Log', link: '/zh_TW/guide/config-nginx-log' },
            { text: 'Node', link: '/zh_TW/guide/config-node' },
            { text: 'Open AI', link: '/zh_TW/guide/config-openai' },
            { text: 'Plugin', link: '/zh_TW/guide/config-plugin' },
            { text: 'Server', link: '/zh_TW/guide/config-server' },
            { text: 'Site Check', link: '/zh_TW/guide/config-sitecheck' },
            { text: 'Terminal', link: '/zh_TW/guide/config-terminal' },
            { text: 'Webauthn', link: '/zh_TW/guide/config-webauthn' }
          ]
        },
        {
          text: '環境變量',
          collapsed: false,
          items: [
            { text: '參考手冊', link: '/zh_TW/guide/env' },
          ]
        },
        {
          text: '附錄',
          collapsed: false,
          items: [
            { text: 'Docker WebSocket 修復', link: '/zh_TW/guide/docker-websocket-fix' },
            { text: 'Nginx 代理示例', link: '/zh_TW/guide/nginx-proxy-example' },
            { text: '重置密碼', link: '/zh_TW/guide/reset-password' },
            { text: '開源協議', link: '/zh_TW/guide/license' }
          ]
        }
      ]
    },

    docFooter: {
      prev: '上一頁',
      next: '下一頁'
    },
    returnToTopLabel: '返回頂部',
    outline: {
      label: '導航欄'
    },
    darkModeSwitchLabel: '外觀',
    sidebarMenuLabel: '歸檔',
    lastUpdated: {
      text: '更新於'
    },

    search: {
      provider: 'local',
      options: {
        locales: {
          zh_TW: {
            translations: {
              button: {
                buttonText: '搜尋文件',
                buttonAriaLabel: '搜尋文件'
              },
              modal: {
                noResultsText: '無法找到相關結果',
                resetButtonTitle: '清除查詢條件',
                footer: {
                  selectText: '選擇',
                  navigateText: '切換',
                  closeText: '關閉'
                }
              }
            }
          }
        }
      }
    }
  }
}
