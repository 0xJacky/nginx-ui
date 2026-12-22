import type { ProbeKindInfo } from '@/api/site_navigation'
import { translatePluginText } from './text'

export interface ProbeKindOption {
  label: string
  value: string
}

/** Name of a probe kind; one whose plugin is gone is marked as unavailable. */
export function probeKindLabel(kinds: ProbeKindInfo[], kind: string | undefined, builtinLabel: string): string {
  if (!kind)
    return builtinLabel
  const known = kinds.find(item => item.kind === kind)
  return known
    ? translatePluginText(known.name)
    : $gettext('%{kind} (unavailable)', { kind })
}

/**
 * Options of a check method selector: the built-in check, every kind a plugin
 * offers, and the selected kind even if its plugin is gone.
 */
export function createProbeKindOptions(kinds: ProbeKindInfo[], selected: string, builtinLabel: string): ProbeKindOption[] {
  const values = [
    '',
    ...kinds.map(kind => kind.kind),
  ]
  if (!values.includes(selected))
    values.push(selected)
  return values.map(value => ({
    value,
    label: probeKindLabel(kinds, value, builtinLabel),
  }))
}
