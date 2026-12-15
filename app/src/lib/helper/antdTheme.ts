import { ConfigProvider, theme } from 'antdv-next'

/** Theme config shared by the declarative provider and the static message holder. */
export function antdThemeConfig(isDark: boolean) {
  return {
    algorithm: isDark ? theme.darkAlgorithm : theme.defaultAlgorithm,
  }
}

/** The global configurator ConfigProvider.config exposes. */
type ThemeConfigurator = (config: Parameters<typeof ConfigProvider.config>[0]) => void

/**
 * Publishes the app theme to antdv-next's global config. The static message and
 * notification holders are created lazily by the first static call and render
 * their own ConfigProvider from that global value, so without this the dark
 * algorithm never reaches them and toasts paint light. App.vue owns the call;
 * the configurator parameter exists so a unit test can prove the dark and light
 * updates without touching global module state.
 */
export function syncStaticHolderTheme(
  isDark: boolean,
  configure: ThemeConfigurator = ConfigProvider.config,
) {
  configure({
    theme: antdThemeConfig(isDark),
  })
}
