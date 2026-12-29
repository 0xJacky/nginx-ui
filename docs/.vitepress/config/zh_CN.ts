import { LocaleSpecificConfig, DefaultTheme } from 'vitepress'
import { guideSidebar } from './guide'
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
      ...guideSidebar('zh_CN')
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
