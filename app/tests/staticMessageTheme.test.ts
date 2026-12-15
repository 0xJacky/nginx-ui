import { theme } from 'antdv-next'
import { globalConfig } from 'antdv-next/dist/config-provider/index.js'
import { describe, expect, mock, test } from 'bun:test'
import { syncStaticHolderTheme } from '../src/lib/helper/antdTheme'

// antdv-next creates the static message holder lazily on the first message
// call and renders its own ConfigProvider with `globalConfig().theme.value`
// (dist/message/index.js:98; the notification holder at
// dist/notification/index.js:95 does the same). ConfigProvider.config is the
// only writer of that value, so asserting it proves the holder receives the
// app theme without mounting the app or needing a DOM.
describe('static message holder theme', () => {
  test('an injected configurator receives the dark algorithm', () => {
    const configure = mock(() => {})
    syncStaticHolderTheme(true, configure)
    expect(configure).toHaveBeenCalledWith({
      theme: {
        algorithm: theme.darkAlgorithm,
      },
    })
  })

  test('an injected configurator receives the default algorithm', () => {
    const configure = mock(() => {})
    syncStaticHolderTheme(false, configure)
    expect(configure).toHaveBeenCalledWith({
      theme: {
        algorithm: theme.defaultAlgorithm,
      },
    })
  })

  test('dark mode publishes the dark algorithm', () => {
    syncStaticHolderTheme(true)
    expect(globalConfig().theme.value).toEqual({ algorithm: theme.darkAlgorithm })
  })

  test('light mode publishes the default algorithm', () => {
    syncStaticHolderTheme(false)
    expect(globalConfig().theme.value).toEqual({ algorithm: theme.defaultAlgorithm })
  })
})
