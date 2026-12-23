import type { BasicAuthChange, BasicAuthFile, BasicAuthMode, BasicAuthReference } from '@/api/basic_auth'

// Values of the choices that are not a file. They never collide with one,
// because the identifier of a file cannot contain a colon.
export const OffValue = ':off'
export const InheritValue = ':inherit'

interface BlockState {
  mode: BasicAuthMode
  slug?: string
}

/** Select value of a block; undefined for directives Nginx UI does not manage. */
export function selectValue(state?: BlockState): string | undefined {
  switch (state?.mode) {
    case 'file':
      return state.slug
    case 'inherit':
      return InheritValue
    case 'off':
    case 'acme':
      return OffValue
    default:
      return undefined
  }
}

export function toChange(value: string, server: number, location?: number): BasicAuthChange {
  const target = location === undefined
    ? { server }
    : { server, location }
  if (value === OffValue)
    return { ...target, mode: 'off' }
  if (value === InheritValue)
    return { ...target, mode: 'inherit' }
  return { ...target, mode: 'file', slug: value }
}

export function fileOptions(files: Pick<BasicAuthFile, 'name' | 'slug'>[], currentSlug?: string) {
  const options = files.map(f => ({ label: f.name, value: f.slug }))
  // A site can use a file that no longer exists or was created on another
  // node; keep it selectable so the select does not show a raw value.
  if (currentSlug && !files.some(f => f.slug === currentSlug)) {
    options.push({
      label: $gettext('%{slug} (missing)', { slug: currentSlug }),
      value: currentSlug,
    })
  }
  return options
}

/** Sites and other configuration files that use a password file, each once. */
export function usersOf(references: Pick<BasicAuthReference, 'site' | 'file'>[]) {
  return {
    sites: [
      ...new Set(references.filter(ref => ref.site).map(ref => ref.site)),
    ],
    files: [
      ...new Set(references.filter(ref => !ref.site).map(ref => ref.file)),
    ],
  }
}
