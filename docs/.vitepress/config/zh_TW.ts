import { LocaleSpecificConfig, DefaultTheme } from 'vitepress'
import { guideSidebar } from './guide'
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
      ...guideSidebar('zh_TW')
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
