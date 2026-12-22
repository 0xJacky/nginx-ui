import { useUserStore } from '@/pinia'

/**
 * What the interface hides from a read-only user. The server refuses these
 * actions anyway; hiding them only spares the user the refusal.
 */
export function useReadOnly() {
  const { isReadOnly } = storeToRefs(useUserStore())

  /** Bind to a StdCurd to leave only its list and detail view. */
  const curdProps = computed(() => isReadOnly.value
    ? {
        disableAdd: true,
        disableEdit: true,
        disableDelete: true,
        disableTrash: true,
      }
    : {})

  return { isReadOnly, curdProps }
}
