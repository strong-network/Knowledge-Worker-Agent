<!-- Copyright 2026 Citrix Systems, Inc. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

<script setup lang="ts">
// The chat list: Starred, the user's own folders, Temporary and Recent, each a
// folder that opens and closes. A chat is in one of them. The header sorts the
// list and starts a folder.
import { computed, nextTick, ref, watch } from 'vue'
import { useSessionsStore } from '../../stores/sessions'
import { useFoldersStore, RECENT_SHORT, colorVar, folderNameProblem, type ChatGroup, type ChatNode } from '../../stores/folders'
import { loadFlag, saveFlag } from '../../utils/sectionState'
import { vTip } from '../../directives/tip'
import ActionMenu, { type MenuEntry } from '../ActionMenu.vue'
import Icon from '../Icon.vue'
import ChatRow from './ChatRow.vue'
import FolderHeader from './FolderHeader.vue'

const sessionsStore = useSessionsStore()
const folders = useFoldersStore()

// ── "Chat sessions" umbrella section ──
// Mirrors the Projects / Scheduled tasks sections: one collapsible top-level
// group whose state is remembered across reloads.
const SECTION_COLLAPSED_KEY = 'chatSessionsCollapsed'
const sectionCollapsed = ref(loadFlag(SECTION_COLLAPSED_KEY, false))
function toggleSection() {
  sectionCollapsed.value = !sectionCollapsed.value
  saveFlag(SECTION_COLLAPSED_KEY, sectionCollapsed.value)
}

const tree = computed(() => folders.tree)
const groups = computed<ChatGroup[]>(() => [
  tree.value.starred,
  ...tree.value.folders,
  ...(tree.value.temporary.chats.length ? [tree.value.temporary] : []),
  tree.value.recent,
])
const anyChats = computed(() => groups.value.some(g => g.chats.length))

// Recent shows its newest few until "Show all".
function shown(g: ChatGroup): ChatNode[] {
  return g.kind === 'recent' && !folders.recentAll ? g.chats.slice(0, RECENT_SHORT) : g.chats
}

const sortItems = computed<MenuEntry[]>(() => [
  { kind: 'heading', label: 'Sort by' },
  { label: 'Last activity', checked: folders.sortMode === 'activity', action: () => folders.setSort('activity') },
  { label: 'Name', checked: folders.sortMode === 'name', action: () => folders.setSort('name') },
  'divider',
  { kind: 'note', label: 'Starred always stays on top', icon: 'star', iconClass: 'kwa-star' },
])

// ── New folder ──
// An inline row under Starred. Enter saves, Escape or an empty name cancels.
// From a chat's Move to folder ▸ New folder…, the chat moves into it.
const creating = ref(false)
const newName = ref('')
const newProblem = ref('')
const newInput = ref<HTMLInputElement | null>(null)
// The field is in the list of groups, where a plain ref would be an array.
function setNewInput(el: unknown) { newInput.value = el as HTMLInputElement | null }
let moveAfter: string | null = null
let returnFocus: HTMLElement | null = null
let saving = false

watch(() => folders.newFolderRequest, (r) => {
  if (!r) return
  folders.newFolderRequest = null
  void startCreate(r.chatId)
}, { immediate: true })

async function startCreate(chatId?: string) {
  if (sectionCollapsed.value) toggleSection()
  returnFocus = document.activeElement instanceof HTMLElement ? document.activeElement : null
  moveAfter = chatId ?? null
  newName.value = ''
  newProblem.value = ''
  creating.value = true
  await nextTick()
  newInput.value?.focus()
}
function endCreate(refocus: boolean) {
  creating.value = false
  newProblem.value = ''
  moveAfter = null
  if (refocus) void nextTick(() => (returnFocus?.isConnected ? returnFocus : document.getElementById('new-folder-btn'))?.focus())
}
async function saveCreate(fromEnter: boolean) {
  if (!creating.value || saving) return
  const name = newName.value.trim()
  if (!name) { endCreate(fromEnter); return }
  const wrong = folderNameProblem(name, folders.folders)
  if (wrong) {
    if (fromEnter) newProblem.value = wrong
    else endCreate(false)
    return
  }
  saving = true
  try {
    const f = await folders.create(name)
    const chat = moveAfter
    creating.value = false
    moveAfter = null
    if (chat) await folders.move(chat, f.id)
    await nextTick()
    if (fromEnter) {
      const sel = chat ? `#sessions-list .cr-main[data-id="${CSS.escape(chat)}"]` : `#sessions-list [data-folder="${CSS.escape(f.id)}"] .fh-toggle`
      document.querySelector<HTMLElement>(sel)?.focus()
    }
  } catch (e) {
    if (fromEnter) newProblem.value = e instanceof Error ? e.message : "Couldn't create the folder. Try again."
    else {
      endCreate(false)
      ;(window as any).showToast?.("Couldn't create the folder. Try again.")
    }
  } finally {
    saving = false
  }
}
</script>

<template>
  <div id="sessions-list">
    <div class="cs-header">
      <button class="ph-toggle" :aria-expanded="!sectionCollapsed" @click="toggleSection">
        <span class="ph-caret" :class="{ open: !sectionCollapsed }" aria-hidden="true">›</span>
        <span class="ph-label">Chat sessions</span>
      </button>
      <template v-if="!sectionCollapsed">
        <ActionMenu variant="icon" label="Sort folders and chats" menu-label="Sort folders and chats" tip="Sort" :items="sortItems">
          <template #trigger><Icon name="sort" :size="16" /></template>
        </ActionMenu>
        <button id="new-folder-btn" type="button" class="cs-icon-btn" aria-label="New folder" v-tip="'New folder'" @click="startCreate()">
          <Icon name="folderPlus" :size="16" />
        </button>
      </template>
    </div>

    <template v-if="!sectionCollapsed">
      <template v-for="g in groups" :key="g.id">
        <div v-if="g.kind === 'recent'" class="cl-gap" aria-hidden="true"></div>
        <section class="cl-group" :data-folder="g.id" :class="[g.kind, { 'first-own': g.id === tree.folders[0]?.id }]">
          <FolderHeader
            :group="g"
            :count="g.chats.length"
            :collapsed="folders.isCollapsed(g.id)"
            @toggle="folders.toggleCollapsed(g.id)"
          />
          <template v-if="!folders.isCollapsed(g.id)">
            <template v-for="node in shown(g)" :key="node.session.id">
              <ChatRow :session="node.session" />
              <ChatRow v-for="sc in node.sides" :key="sc.id" :session="sc" side />
            </template>
            <div v-if="!g.chats.length" class="cl-empty">No chats</div>
            <button
              v-if="g.kind === 'recent' && g.chats.length > RECENT_SHORT"
              type="button"
              class="cl-more"
              @click="folders.setRecentAll(!folders.recentAll)"
            >
              <template v-if="folders.recentAll">Show less</template>
              <template v-else>Show all {{ g.chats.length }} <Icon name="chevronRight" :size="12" /></template>
            </button>
          </template>
        </section>
        <div v-if="g.kind === 'starred' && creating" class="cl-new">
          <span class="cl-new-swatch" :style="{ background: colorVar(folders.nextColor()) }" aria-hidden="true"></span>
          <div class="cl-new-field">
            <input
              :ref="setNewInput"
              v-model="newName"
              class="cl-new-input"
              aria-label="New folder name"
              placeholder="Folder name"
              :aria-invalid="newProblem ? 'true' : undefined"
              :aria-describedby="newProblem ? 'cl-new-error' : undefined"
              @input="newProblem = ''"
              @keydown.enter.prevent="saveCreate(true)"
              @keydown.esc.stop.prevent="endCreate(true)"
              @blur="saveCreate(false)"
            />
            <div v-if="newProblem" id="cl-new-error" class="cl-error" role="alert">{{ newProblem }}</div>
          </div>
        </div>
      </template>
      <div v-if="!anyChats && !sessionsStore.sessions.length" class="list-empty">No chats yet</div>
    </template>
  </div>
</template>

<style scoped>
#sessions-list { flex: 1; overflow-y: auto; padding: 4px 6px 8px; }

/* Umbrella "Chat sessions" header — mirrors ProjectsSection / ScheduledTasksSection.
   Those sections have no container padding, so their header sits at 12px. This
   list already pads 6px, hence 6px here to land on the same 12px column. */
.cs-header { display: flex; align-items: center; padding: 6px 2px 4px 6px; gap: 2px; min-height: 38px; }
.ph-toggle {
  display: flex; align-items: center; gap: 6px; flex: 1;
  font-size: 11px; font-weight: 600; color: var(--text3); text-transform: uppercase;
  letter-spacing: .06em; background: none; border: none; cursor: pointer;
  font-family: inherit; text-align: left; padding: 0;
}
.ph-toggle:hover { color: var(--text2); }
.ph-caret {
  display: inline-flex; align-items: center; justify-content: center;
  width: 12px; font-size: 14px; color: var(--text3); transition: transform .12s; text-transform: none;
}
.ph-caret.open { transform: rotate(90deg); }
.ph-label { flex: 1; }
.cs-icon-btn {
  display: inline-flex; align-items: center; justify-content: center;
  width: 28px; height: 28px; border: none; border-radius: 6px;
  background: none; color: var(--text2); cursor: pointer;
}
.cs-icon-btn:hover { color: var(--text); background: var(--hover); }
.cs-icon-btn:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }

.cl-group.first-own { margin-top: 6px; }
.cl-gap { height: 8px; }
.cl-empty { padding: 4px 10px 6px 40px; font-size: 12px; color: var(--text2); }
.cl-more {
  display: inline-flex; align-items: center; gap: 2px;
  margin: 2px 0 4px 30px; padding: 4px 6px; border: none; border-radius: 5px; background: none;
  font: inherit; font-size: 12px; font-weight: 600; color: var(--accent2); cursor: pointer;
}
.cl-more:hover { background: var(--hover); }
.cl-more:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
.cl-new { display: flex; align-items: flex-start; gap: 8px; padding: 4px 10px 4px 30px; }
.cl-new-swatch { width: 10px; height: 10px; border-radius: 3px; flex-shrink: 0; margin: 8px 2px 0; }
.cl-new-field { flex: 1; min-width: 0; }
.cl-new-input {
  width: 100%; height: 26px; padding: 0 8px;
  border: 1px solid var(--accent); border-radius: 6px;
  background: var(--surface); color: var(--text); font: inherit; font-size: 13px; font-weight: 600;
}
.cl-new-input[aria-invalid="true"] { border-color: var(--red); }
.cl-error { margin-top: 4px; font-size: 12px; line-height: 1.35; color: var(--red); }
.list-empty { padding: 20px; text-align: center; color: var(--text3); font-size: 12px; }
</style>
