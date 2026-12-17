<!-- Copyright 2026 Citrix Systems, Inc. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

<script setup lang="ts">
// A note the agent kept or forgot in this chat, under the turn: what, with
// Undo. The agent says so in its reply too.
import { computed } from 'vue'
import type { ChatNote } from '../../stores/memory'
import { useMemoryStore } from '../../stores/memory'
import Icon from '../Icon.vue'

const props = defineProps<{ item: ChatNote }>()
const memory = useMemoryStore()

const gone = computed(() => props.item.note.state === 'deleted')
const label = computed(() => {
  if (props.item.action === 'forgot') return gone.value ? 'Forgot:' : 'Kept after all:'
  if (gone.value) return 'Forgotten:'
  if (props.item.note.state === 'superseded') return 'Remembered, since replaced:'
  return 'Remembered:'
})
const button = computed(() => {
  const s = props.item.note.state
  if (s === 'deleted') return props.item.action === 'forgot' ? 'Undo' : 'Add it back'
  if (s === 'active' || s === 'proposed') return props.item.action === 'remembered' ? 'Undo' : ''
  return ''
})

function act() {
  const n = props.item.note
  if (n.state === 'deleted') void memory.restore(n)
  else void memory.remove(n, undefined, 'undone')
}
</script>

<template>
  <div class="memory-row" :class="{ gone }" role="status">
    <Icon name="memory" :size="15" class="mr-icon" />
    <span class="mr-text"><strong>{{ label }}</strong> {{ item.note.text }}</span>
    <button v-if="button" type="button" class="mr-btn" @click="act">{{ button }}</button>
  </div>
</template>

<style scoped>
.memory-row {
  display: flex; align-items: center; gap: 10px;
  max-width: 812px; margin: 4px auto 14px; padding: 9px 14px;
  border: 1px solid var(--border); border-radius: 10px; background: var(--surface2);
  font-size: 13.5px; color: var(--text);
}
.memory-row.gone { color: var(--text2); }
.mr-icon { color: var(--accent2); }
.mr-text { flex: 1; min-width: 0; }
.mr-btn {
  flex-shrink: 0; padding: 4px 10px; border: 1px solid var(--border); border-radius: 7px;
  background: var(--surface); color: var(--text); font: inherit; font-size: 13px; cursor: pointer;
}
.mr-btn:hover { background: var(--hover); }
.mr-btn:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
</style>
