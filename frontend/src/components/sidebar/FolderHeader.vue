<!-- Copyright 2026 Citrix Systems, Inc. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

<script setup lang="ts">
// A folder's row in the chat list: a button that opens and closes it, with
// the folder's star, color or clock, its name and how many chats it holds.
// A folder of the user's own also has a menu (⋯ or a right-click): Rename,
// Color and Delete folder. Starred, Temporary and Recent have none.
import { computed, nextTick, ref } from 'vue'
import { useFoldersStore, COLOR_NAMES, colorVar, folderNameProblem, type ChatGroup } from '../../stores/folders'
import { FOLDER_COLORS } from '../../api'
import ActionMenu, { type MenuEntry } from '../ActionMenu.vue'
import Icon from '../Icon.vue'

const props = defineProps<{ group: ChatGroup; collapsed: boolean; count: number }>()
const emit = defineEmits<{ (e: 'toggle'): void }>()

const folders = useFoldersStore()
const own = computed(() => props.group.kind === 'folder')
const toggleBtn = ref<HTMLButtonElement | null>(null)
const menu = ref<InstanceType<typeof ActionMenu> | null>(null)
const optionsName = computed(() => `${props.group.name} folder options`)

function onContextMenu(e: MouseEvent) {
  if (!own.value) return
  e.preventDefault()
  const r = toggleBtn.value?.getBoundingClientRect()
  if (e.button === 2 || !r) menu.value?.openAt(e.clientX, e.clientY, toggleBtn.value)
  else menu.value?.openAt(r.left + 24, r.bottom, toggleBtn.value)
}

// ── Rename ──
const renaming = ref(false)
const value = ref('')
const problem = ref('')
const saving = ref(false)
const input = ref<HTMLInputElement | null>(null)
async function startRename() {
  value.value = props.group.name
  problem.value = ''
  renaming.value = true
  await nextTick()
  input.value?.focus()
  input.value?.select()
}
function stop(refocus: boolean) {
  renaming.value = false
  problem.value = ''
  if (refocus) void nextTick(() => toggleBtn.value?.focus())
}
// Enter saves, Escape cancels. Leaving the field saves a valid name and
// otherwise keeps the old one.
async function save(refocus: boolean) {
  if (!renaming.value || saving.value) return
  const name = value.value.trim()
  if (name === props.group.name) { stop(refocus); return }
  const wrong = folderNameProblem(name, folders.folders, props.group.id)
  if (wrong) {
    if (refocus) problem.value = wrong
    else stop(false)
    return
  }
  saving.value = true
  try {
    await folders.rename(props.group.id, name)
    stop(refocus)
  } catch (e) {
    if (refocus) {
      problem.value = e instanceof Error ? e.message : "Couldn't rename the folder. Try again."
    } else {
      stop(false)
      ;(window as any).showToast?.(`Couldn't rename "${props.group.name}". Try again.`)
    }
  } finally {
    saving.value = false
  }
}

const items = computed<MenuEntry[]>(() => {
  const f = folders.folderById.get(props.group.id)
  if (!f) return []
  const n = props.count
  return [
    { label: 'Rename', icon: 'pencil', action: () => { void startRename() } },
    {
      kind: 'swatches',
      label: 'Color',
      icon: 'palette',
      options: FOLDER_COLORS.map(c => ({
        label: COLOR_NAMES[c], color: colorVar(c), pressed: f.color === c, choose: () => { void folders.recolor(f.id, c) },
      })),
    },
    'divider',
    {
      label: 'Delete folder',
      icon: 'trash',
      danger: true,
      description: n === 0 ? 'This folder is empty.' : n === 1 ? 'Its chat moves to Recent.' : `Its ${n} chats move to Recent.`,
      action: () => { void folders.remove(f.id) },
    },
  ]
})
</script>

<template>
  <div class="folder-head" :class="[group.kind, { own, renaming }]">
    <div v-if="renaming" class="fh-edit">
      <span class="fh-swatch" :style="{ background: colorVar(group.color) }" aria-hidden="true"></span>
      <div class="fh-field">
        <input
          ref="input"
          v-model="value"
          class="fh-input"
          aria-label="Folder name"
          placeholder="Folder name"
          :aria-invalid="problem ? 'true' : undefined"
          :aria-describedby="problem ? `fh-error-${group.id}` : undefined"
          @input="problem = ''"
          @keydown.enter.prevent="save(true)"
          @keydown.esc.stop.prevent="stop(true)"
          @blur="save(false)"
        />
        <div v-if="problem" :id="`fh-error-${group.id}`" class="fh-error" role="alert">{{ problem }}</div>
      </div>
    </div>
    <button
      v-else
      ref="toggleBtn"
      type="button"
      class="fh-toggle"
      :aria-expanded="!collapsed"
      :title="group.name"
      @click="emit('toggle')"
      @contextmenu="onContextMenu"
    >
      <Icon :name="collapsed ? 'chevronRight' : 'chevronDown'" :size="14" class="fh-chevron" />
      <Icon v-if="group.kind === 'starred'" name="star" :size="14" filled class="kwa-star" />
      <Icon v-else-if="group.kind === 'recent'" name="clock" :size="14" class="fh-icon" />
      <Icon v-else-if="group.kind === 'temporary'" name="timer" :size="14" class="fh-icon" />
      <span v-else class="fh-swatch" :style="{ background: colorVar(group.color) }" aria-hidden="true"></span>
      <span class="fh-name">{{ group.name }}</span>
      <span class="fh-count"><span class="sr-only">, </span>{{ count }}<span class="sr-only"> {{ count === 1 ? 'chat' : 'chats' }}</span></span>
    </button>
    <div v-if="own && !renaming" class="fh-actions">
      <ActionMenu ref="menu" :items="items" :label="optionsName" :menu-label="optionsName" />
    </div>
  </div>
</template>

<style scoped>
.folder-head { position: relative; margin-top: 2px; }
.fh-toggle {
  display: flex; align-items: center; gap: 8px;
  width: 100%; height: 30px; padding: 0 10px 0 8px;
  border: none; border-radius: 6px; background: none; cursor: pointer;
  font: inherit; font-size: 13px; font-weight: 600; color: var(--text); text-align: left;
}
.fh-toggle:hover,
.folder-head:has(.am.open) .fh-toggle { background: var(--hover); }
.fh-toggle:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
.fh-chevron, .fh-icon { color: var(--text2); }
.fh-swatch { width: 10px; height: 10px; border-radius: 3px; flex-shrink: 0; margin: 0 2px; }
.fh-name { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.fh-count { font-size: 12px; font-weight: 400; color: var(--text2); flex-shrink: 0; }
.fh-actions {
  position: absolute; right: 4px; top: 1px; bottom: 1px;
  display: flex; align-items: center;
  opacity: 0; pointer-events: none; transition: opacity .1s;
  background: var(--hover); border-radius: 5px;
}
.folder-head:hover .fh-actions,
.folder-head:focus-within .fh-actions,
.fh-actions:has(.am.open) { opacity: 1; pointer-events: auto; }
@media (pointer: coarse) {
  .folder-head.own .fh-toggle { padding-right: 34px; }
  .fh-actions { opacity: 1; pointer-events: auto; background: none; }
}
.fh-edit { display: flex; align-items: flex-start; gap: 8px; padding: 3px 10px 3px 30px; }
.fh-edit .fh-swatch { margin-top: 9px; }
.fh-field { flex: 1; min-width: 0; }
.fh-input {
  width: 100%; height: 26px; padding: 0 8px;
  border: 1px solid var(--accent); border-radius: 6px;
  background: var(--surface); color: var(--text); font: inherit; font-size: 13px; font-weight: 600;
}
.fh-input[aria-invalid="true"] { border-color: var(--red); }
.fh-error { margin-top: 4px; font-size: 12px; line-height: 1.35; color: var(--red); }
</style>
