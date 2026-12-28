import type { MaybeRefOrGetter, WatchSource } from 'vue'
import { useClipboard } from '@vueuse/core'

/**
 * Whether a click inside a row lands on something that acts on its own: a
 * button, a link, or the selection checkbox and its cell. Such a click does
 * not open the row.
 */
export function actsOnItsOwn(target: EventTarget | null): boolean {
  const el = target as HTMLElement | null
  if (!el?.closest)
    return false
  return !!el.closest('button, a, input, label') || !!el.closest('td')?.querySelector('input[type="checkbox"]')
}

/**
 * Rows ticked in a table and "Copy as JSON" for them. The selection clears
 * when any of resetOn changes, such as the filter, since the rows it named
 * are gone.
 */
export function useCopySelection<T>(
  rows: MaybeRefOrGetter<T[]>,
  keyOf: (row: T) => string | number,
  valueOf: (row: T) => unknown,
  resetOn: WatchSource[],
) {
  const selectedKeys = ref<(string | number)[]>([])
  const rowSelection = computed(() => ({
    selectedRowKeys: selectedKeys.value,
    onChange: (keys: (string | number)[]) => {
      selectedKeys.value = [...keys]
    },
  }))

  function clear() {
    selectedKeys.value = []
  }

  watch(resetOn, clear, { deep: true })

  // legacy copies over plain HTTP too, where the Clipboard API is missing.
  const { copy } = useClipboard({ legacy: true })
  const { message } = useGlobalApp()

  /** The ticked rows as JSON, in the order of the table. */
  function selectedJson(): { json: string, count: number } {
    const keys = new Set(selectedKeys.value)
    const picked = toValue(rows).filter(r => keys.has(keyOf(r))).map(valueOf)
    return {
      json: JSON.stringify(picked, null, 2),
      count: picked.length,
    }
  }

  async function copySelected() {
    const { json, count } = selectedJson()
    try {
      await copy(json)
      message.success($ngettext('Copied %{n} row', 'Copied %{n} rows', count, {
        n: String(count),
      }))
    }
    catch {
      message.error($gettext('Could not copy'))
    }
  }

  return {
    selectedKeys,
    rowSelection,
    clear,
    selectedJson,
    copySelected,
  }
}
