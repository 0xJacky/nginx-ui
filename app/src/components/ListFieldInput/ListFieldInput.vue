<script setup lang="ts">
import { DeleteOutlined, HolderOutlined, PlusOutlined } from '@antdv-next/icons'
import Draggable from 'vuedraggable'

interface ListRow {
  /** Stays with the row while it moves, so its input keeps focus and text. */
  key: number
  text: string
}

const props = defineProps<{
  /** Masks every row, for a list of credentials. */
  secret?: boolean
}>()

const items = defineModel<string[]>('value', { required: true })

const container = useTemplateRef<HTMLElement>('container')
const rows = ref<ListRow[]>([])
let nextKey = 0

// Rebuilds the rows only when the list changed from outside (load, Discard,
// or an in-place edit); the echo of our own edits keeps the row keys.
watch(() => [...items.value], list => {
  const same = list.length === rows.value.length
    && list.every((text, index) => text === rows.value[index].text)
  if (!same)
    rows.value = list.map(text => ({ key: nextKey++, text }))
}, { immediate: true })

function commit() {
  items.value = rows.value.map(row => row.text)
}

function setText(row: ListRow, text: string) {
  row.text = text
  commit()
}

function removeRow(index: number) {
  rows.value.splice(index, 1)
  commit()
}

// Adds an empty row and moves the focus into it.
async function addRow() {
  rows.value.push({ key: nextKey++, text: '' })
  commit()
  await nextTick()
  const inputs = container.value?.querySelectorAll<HTMLInputElement>('.list-row input')
  inputs?.[inputs.length - 1]?.focus()
}
</script>

<template>
  <div ref="container" class="list-field">
    <!-- Only the handle starts a drag, so text in the inputs stays selectable. -->
    <Draggable
      :list="rows"
      item-key="key"
      handle=".list-handle"
      ghost-class="list-ghost"
      :animation="150"
      class="list-rows"
      :class="{ 'is-empty': rows.length === 0 }"
      @change="commit"
    >
      <template #item="{ element: row, index }">
        <div class="list-row">
          <HolderOutlined class="list-handle" :aria-label="$gettext('Drag to reorder')" />
          <AInputPassword
            v-if="props.secret"
            :value="row.text"
            autocomplete="new-password"
            @update:value="(text: unknown) => setText(row, String(text ?? ''))"
          />
          <AInput
            v-else
            :value="row.text"
            @update:value="(text: unknown) => setText(row, String(text ?? ''))"
          />
          <AButton
            type="text"
            :aria-label="$gettext('Remove')"
            @click="removeRow(index)"
          >
            <template #icon>
              <DeleteOutlined />
            </template>
          </AButton>
        </div>
      </template>
    </Draggable>
    <!-- Hidden clones of the row controls reserve the same side widths, so the
         Add button spans exactly the input column above it. -->
    <div class="list-row list-add-row">
      <HolderOutlined class="list-handle list-spacer" aria-hidden="true" />
      <AButton block @click="addRow">
        <template #icon>
          <PlusOutlined />
        </template>
        {{ $gettext('Add') }}
      </AButton>
      <AButton
        type="text"
        class="list-spacer"
        tabindex="-1"
        aria-hidden="true"
      >
        <template #icon>
          <DeleteOutlined />
        </template>
      </AButton>
    </div>
  </div>
</template>

<style lang="less" scoped>
.list-field,
.list-rows {
  display: flex;
  flex-direction: column;
  gap: 8px;
}

.list-rows.is-empty {
  display: none;
}

.list-row {
  display: flex;
  align-items: center;
  gap: 4px;
}

.list-handle {
  flex: none;
  align-self: stretch;
  display: flex;
  align-items: center;
  padding: 0 4px 0 0;
  cursor: grab;
  color: var(--ant-color-text-quaternary);
  transition: color 0.2s ease;
}

.list-handle:hover,
.list-row:focus-within .list-handle {
  color: var(--ant-color-text-secondary);
}

/* Invisible stand-ins for the drag handle and remove button, so the add row
   keeps the same column widths. */
.list-spacer {
  visibility: hidden;
  pointer-events: none;
}

.list-ghost {
  opacity: 0.4;
}
</style>
