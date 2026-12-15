import type { RouteLocationNormalizedLoadedGeneric } from 'vue-router'
import gettext from '@/gettext'
import { setHostTranslations } from '@/plugin/translations'

export default async function loadTranslations(route: RouteLocationNormalizedLoadedGeneric) {
  if (gettext.current !== 'en') {
    await fetch(`${import.meta.env.VITE_API_ROOT}/translation/${gettext.current}`).then(async r => {
      setHostTranslations(gettext.current, await r.json())
    })

    if (route?.meta?.name)
      document.title = `${route.meta.name?.()} | Nginx UI`
  }

  watch(() => route, () => {
    if (route?.meta?.name)
      document.title = `${route.meta.name?.()} | Nginx UI`
  })
}
