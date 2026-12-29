/**
 * The complete libraries plugin bundles share, see loadSharedLibraries.
 *
 * They are gathered in a module of their own because the bundler keeps a
 * module that is imported both here and by the host in the entry chunk, with
 * everything it re-exports.
 */
export * as antdvIcons from '@antdv-next/icons'
export * as vueuse from '@vueuse/core'
export * as antdvNext from 'antdv-next'
