import type { SlotRegistration } from '../src/plugin/types'
import { describe, expect, test } from 'bun:test'
import { siteEditPluginTabs } from '../src/views/site/site_edit/components/RightPanel/pluginTabs'

function registration(pluginId: string, extra: Partial<SlotRegistration> = {}): SlotRegistration {
  return {
    pluginId,
    component: {},
    order: 0,
    ...extra,
  }
}

const context = { siteName: 'example.com' }

describe('siteEditPluginTabs', () => {
  test('lists the tabs by order and falls back to the slot key as title', () => {
    const tabs = siteEditPluginTabs({
      'site.edit.tab:sso': [
        registration('a', { order: 2, label: 'Single Sign-On' }),
      ],
      'site.edit.tab:waf': [
        registration('b', { order: 1 }),
      ],
      'site.log.actions': [
        registration('c'),
      ],
    }, context)

    expect(tabs.map(tab => [tab.key, tab.label])).toEqual([
      ['plugin:b:waf', 'waf'],
      ['plugin:a:sso', 'Single Sign-On'],
    ])
  })

  test('keeps the same key of two plugins apart, and off the built-in keys', () => {
    const tabs = siteEditPluginTabs({
      'site.edit.tab:basic': [
        registration('a'),
        registration('b'),
        registration('a'),
      ],
    }, context)

    expect(tabs.map(tab => tab.key)).toEqual(['plugin:a:basic', 'plugin:b:basic'])
  })

  test('asks when() with the site and has no tab before a site is known', () => {
    const slots = {
      'site.edit.tab:sso': [
        registration('a', {
          when: ctx => ctx.siteName === 'example.com',
        }),
      ],
      'site.edit.tab:any': [
        registration('b'),
      ],
    }

    expect(siteEditPluginTabs(slots, context)).toHaveLength(2)
    expect(siteEditPluginTabs(slots, { siteName: 'other.com' }).map(tab => tab.key)).toEqual(['plugin:b:any'])
    expect(siteEditPluginTabs(slots, { siteName: '' })).toEqual([])
  })
})
