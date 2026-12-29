import { beforeEach, describe, expect, test } from 'bun:test'
import { configFavoriteDir, configFavoriteRoute, useConfigFavorites } from '../src/composables/useConfigFavorites'

const { favorites, isFavorite, toggleFavorite, renameFavorites, forgetFavorites } = useConfigFavorites()

function stored() {
  return favorites.value.map(item => `${item.dir}${item.name}`)
}

describe('favorite configurations', () => {
  beforeEach(() => {
    favorites.value = [
      { dir: '', name: 'nginx.conf' },
      { dir: 'app/', name: 'site.conf' },
      { dir: 'app/inner/', name: 'site.conf' },
      { dir: 'app2/', name: 'site.conf' },
    ]
  })

  test('toggling tells files of the same name in other directories apart', () => {
    expect(isFavorite('app/', 'site.conf')).toBe(true)
    expect(isFavorite('', 'site.conf')).toBe(false)
    toggleFavorite('app/', 'site.conf')
    expect(stored()).toEqual(['nginx.conf', 'app/inner/site.conf', 'app2/site.conf'])
    toggleFavorite('app/', 'site.conf')
    expect(isFavorite('app/', 'site.conf')).toBe(true)
  })

  test('renaming a directory moves what is below it and nothing beside it', () => {
    renameFavorites('', 'app', 'my app', true)
    expect(stored()).toEqual([
      'nginx.conf',
      'my%20app/site.conf',
      'my%20app/inner/site.conf',
      'app2/site.conf',
    ])
    expect(configFavoriteDir(favorites.value[2])).toBe('my app/inner')
  })

  test('renaming a file changes that file only', () => {
    renameFavorites('app/', 'site.conf', 'new.conf', false)
    expect(stored()).toEqual([
      'nginx.conf',
      'app/new.conf',
      'app/inner/site.conf',
      'app2/site.conf',
    ])
  })

  test('deleting a directory forgets what is below it and nothing beside it', () => {
    forgetFavorites('', 'app', true)
    expect(stored()).toEqual(['nginx.conf', 'app2/site.conf'])
    forgetFavorites('app2/', 'site.conf', false)
    expect(stored()).toEqual(['nginx.conf'])
  })

  test('the editor route encodes the name and leaves out an empty directory', () => {
    expect(configFavoriteRoute({ dir: 'app/', name: 'a b.conf' })).toEqual({
      path: '/config/a%20b.conf/edit',
      query: { basePath: 'app/' },
    })
    expect(configFavoriteRoute({ dir: '', name: 'nginx.conf' })).toEqual({
      path: '/config/nginx.conf/edit',
      query: { basePath: undefined },
    })
  })
})
