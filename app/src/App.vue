<script setup lang="ts">
import en_US from 'antdv-next/locale/en_US'
import zh_CN from 'antdv-next/locale/zh_CN'
import zh_TW from 'antdv-next/locale/zh_TW'
import loadTranslations from '@/api/translations'
import AppProvider from '@/components/AppProvider'
import { isNodeSwitching } from '@/composables/useNodeSwitch'
import { useSessionExpiry } from '@/composables/useSessionExpiry'
import gettext from '@/gettext'
import { antdThemeConfig, syncStaticHolderTheme } from '@/lib/helper/antdTheme'
import { useSettingsStore } from '@/pinia'

const route = useRoute()

useSessionExpiry()

const media = window.matchMedia('(prefers-color-scheme: dark)')

function callback() {
  const settings = useSettingsStore()
  if (settings.preference_theme === 'auto') {
    if (media.matches)
      settings.set_theme('dark')
    else
      settings.set_theme('light')
  }
  else {
    settings.set_theme(settings.preference_theme)
  }
}

callback()

const devicePrefersTheme = computed(() => {
  return media.matches ? 'dark' : 'light'
})

provide('devicePrefersTheme', devicePrefersTheme)

media.addEventListener('change', callback)

const lang = computed(() => {
  switch (gettext.current) {
    case 'zh_CN':
      return zh_CN
    case 'zh_TW':
      return zh_TW
    default:
      return en_US
  }
})

const settings = useSettingsStore()
const is_theme_dark = computed(() => settings.theme === 'dark')
const appTheme = computed(() => antdThemeConfig(is_theme_dark.value))

// The static message and notification holders live outside the declarative
// ConfigProvider tree, so publish the theme globally before the first toast.
watch(is_theme_dark, isDark => syncStaticHolderTheme(isDark), { immediate: true })

loadTranslations(route)
</script>

<template>
  <AConfigProvider
    :theme="appTheme"
    :locale="lang"
    :button="{ autoInsertSpace: false }"
  >
    <AApp>
      <AppProvider>
        <!-- Keyed by node: switching nodes remounts the whole layout, so every
             page, socket and store subscriber starts over against the new node.
             It stays unmounted until the switch reaches its landing page. -->
        <RouterView v-slot="{ Component }">
          <component :is="Component" v-if="!isNodeSwitching" :key="settings.node.id" />
        </RouterView>
      </AppProvider>
    </AApp>
  </AConfigProvider>
</template>

<style lang="less">
@import "antdv-next/dist/reset.css";

.dark {
  h1, h2, h3, h4, h5, h6, p, div {
    color: #fafafa;
  }

  .ant-checkbox-indeterminate {
    background-color: transparent !important;
  }

  .ant-layout-header {
    background-color: #141414 !important;
  }

  .ant-layout-sider {
    .ant-menu {
      border-right: 0 !important;
    }

    &.ant-layout-sider-has-trigger {
      padding-bottom: 0;
    }
  }

  // 暗夜模式滚动条样式
  ::-webkit-scrollbar {
    width: 8px;
    height: 8px;
  }

  ::-webkit-scrollbar-track {
    background: #1a1a1a;
    border-radius: 4px;
  }

  ::-webkit-scrollbar-thumb {
    background: #3a3a3a;
    border-radius: 4px;
    transition: background 0.3s ease;

    &:hover {
      background: #4a4a4a;
    }

    &:active {
      background: #555555;
    }
  }

  // Firefox 滚动条样式
  * {
    scrollbar-width: thin;
    scrollbar-color: #3a3a3a #1a1a1a;
  }
}

// 浅色模式滚动条样式
::-webkit-scrollbar {
  width: 8px;
  height: 8px;
}

::-webkit-scrollbar-track {
  background: #f0f0f0;
  border-radius: 4px;
}

::-webkit-scrollbar-thumb {
  background: #d0d0d0;
  border-radius: 4px;
  transition: background 0.3s ease;

  &:hover {
    background: #b0b0b0;
  }

  &:active {
    background: #909090;
  }
}

// Firefox 滚动条样式
* {
  scrollbar-width: thin;
  scrollbar-color: #d0d0d0 #f0f0f0;
}

.ant-layout-header {
  padding: 0 !important;
  background-color: #fff !important;
}

.ant-layout-sider {
  .ant-menu {
    border-inline-end: none !important;
  }
}

// antdv-next 1.6.0 sets the select text colour again in each variant rule
// (`.ant-select.ant-select-outlined`, 0-2-0), which beats its own
// `.ant-select-disabled` (0-1-0), so a disabled select keeps full-contrast
// text. antd 6 sets no colour there. The repeated class outranks the variant
// rule. The select and its content are divs, so both colours are set here
// too, or `.dark div` above paints them over.
.ant-select.ant-select.ant-select-disabled {
  --ant-select-color: var(--ant-color-text-disabled);
  color: var(--ant-select-color);

  .ant-select-content {
    color: inherit;
  }
}

@media (max-width: 512px) {
  .ant-card {
    border-radius: 0;
  }
}
</style>

<style lang="less" scoped>

</style>
