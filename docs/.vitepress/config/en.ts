import { LocaleSpecificConfig, DefaultTheme } from 'vitepress'
import { guideSidebar } from './guide'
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
      ...guideSidebar('en')
    }
  }
}
