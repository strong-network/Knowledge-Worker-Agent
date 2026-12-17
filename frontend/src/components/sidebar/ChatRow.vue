<!-- Copyright 2026 Citrix Systems, Inc. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

<script setup lang="ts">
// One chat in the chat list: one line with its state, its name, and its date
// or a tab icon when it's open in a tab. The row is a button that opens the
// chat; Ctrl or Cmd and a click, or a middle click, opens it in a new tab.
// ⋯, a right-click, Shift+F10 and the context menu key open its menu.
import { computed, nextTick, ref } from 'vue'
import { useSessionsStore } from '../../stores/sessions'
import { activityOf } from '../../stores/folders'
import { moveItems } from '../../utils/chatMenu'
import { useTabsStore } from '../../stores/tabs'
import { useStatusStore } from '../../stores/status'
import { useShareStore } from '../../stores/share'
import { useUiStore } from '../../stores/ui'
import { useMe } from '../../composables/useMe'
import { useNow } from '../../composables/useNow'
import { confirmChatDelete } from '../../utils/confirmDelete'
import { formatCompactDate, formatAbsoluteTime } from '../../utils/time'
import { timeLeft, timeLeftLong } from '../../utils/temporary'
import { vTip } from '../../directives/tip'
import ActionMenu, { type MenuEntry } from '../ActionMenu.vue'
import Icon from '../Icon.vue'
import StatusMarker from '../StatusMarker.vue'
import TimerIcon from '../TimerIcon.vue'
import type { Session } from '../../api'

const props = defineProps<{ session: Session; side?: boolean }>()

const sessionsStore = useSessionsStore()
const tabs = useTabsStore()
const status = useStatusStore()
const share = useShareStore()
const ui = useUiStore()
const { me } = useMe()
const now = useNow()

const s = computed(() => props.session)
const name = computed(() => s.value.name || 'Untitled')
const inTab = computed(() => tabs.openSet.has(s.value.id))
const active = computed(() => tabs.shownId === s.value.id)
const state = computed(() => status.stateOf(s.value.id))
const date = computed(() => formatCompactDate(activityOf(s.value), now.value))
const left = computed(() => timeLeft(s.value.expires_at ?? now.value, now.value))
const leftLong = computed(() => timeLeftLong(s.value.expires_at ?? now.value, now.value))
const here = computed(() => (s.value.shared ? share.present(s.value.id) : 0))
const shareTip = computed(() => (here.value ? `Shared. ${here.value} here now` : 'Shared'))
const tooltip = computed(() =>
  s.value.deprecated ? `${name.value} (deprecated GitHub Copilot session, read-only)` : `${name.value}\nLast active ${formatAbsoluteTime(s.value.activity_at)}`,
)

const row = ref<HTMLButtonElement | null>(null)
const menu = ref<InstanceType<typeof ActionMenu> | null>(null)

function open(e: MouseEvent) {
  if (e.ctrlKey || e.metaKey) { tabs.openInNewTab(s.value.id); return }
  void sessionsStore.switchSession(s.value.id)
  ui.showChat()
}
function onAuxClick(e: MouseEvent) {
  if (e.button === 1) tabs.openInNewTab(s.value.id)
}
// A right-click opens the menu at the pointer; the context menu key and
// Shift+F10, which fire the same event, open it under the row.
function onContextMenu(e: MouseEvent) {
  e.preventDefault()
  const r = row.value?.getBoundingClientRect()
  if (e.button === 2 || !r) menu.value?.openAt(e.clientX, e.clientY, row.value)
  else menu.value?.openAt(r.left + 24, r.bottom, row.value)
}

// ── Rename ──
const renaming = ref(false)
const renameValue = ref('')
const input = ref<HTMLInputElement | null>(null)
async function startRename() {
  renameValue.value = s.value.name
  renaming.value = true
  await nextTick()
  input.value?.focus()
  input.value?.select()
}
// Enter saves and Escape cancels, and both hand focus back to the row. A click
// elsewhere saves and leaves focus where it went. A blank or unchanged name
// keeps the old one.
async function submitRename(refocus = false) {
  if (!renaming.value) return
  renaming.value = false
  const value = renameValue.value.trim()
  if (refocus) void nextTick(() => row.value?.focus())
  if (value && value !== s.value.name) await sessionsStore.renameSession(s.value.id, value)
}
function cancelRename() {
  renaming.value = false
  void nextTick(() => row.value?.focus())
}

// ── Actions ──
function rowButtons(): HTMLElement[] {
  return Array.from(document.querySelectorAll<HTMLElement>('#sessions-list .cr-main')).filter(el => el.offsetParent)
}
// Moving a chat draws its row anew in another group: focus follows it rather
// than dropping to the page.
async function thenRefocus(done: Promise<unknown>) {
  const id = s.value.id
  await done
  await nextTick()
  if (!document.activeElement || document.activeElement === document.body) {
    document.querySelector<HTMLElement>(`#sessions-list .cr-main[data-id="${CSS.escape(id)}"]`)?.focus()
  }
}
async function deleteChat() {
  const { ok, deleteNotes, forgetMemory } = await confirmChatDelete(s.value.id, s.value)
  if (!ok) return
  // Focus goes to the next chat in the list, else the one before, else New chat.
  const rows = rowButtons()
  const at = rows.findIndex(el => el.dataset.id === s.value.id)
  const near = at < 0 ? undefined : (rows[at + 1] ?? rows[at - 1])?.dataset.id
  await sessionsStore.deleteSession(s.value.id, deleteNotes, forgetMemory)
  await nextTick()
  const next = near ? document.querySelector<HTMLElement>(`#sessions-list .cr-main[data-id="${CSS.escape(near)}"]`) : null
  if (next) next.focus()
  else document.getElementById('new-chat-btn')?.focus()
}

const actionsName = computed(() => `Actions for "${name.value}"`)
const items = computed<MenuEntry[]>(() => {
  const c = s.value
  const out: MenuEntry[] = [
    inTab.value
      ? { label: 'Go to tab', icon: 'goto', action: () => tabs.activate(c.id) }
      : { label: 'Open in new tab', icon: 'tab', action: () => tabs.openInNewTab(c.id) },
    'divider',
  ]
  const rename: MenuEntry = { label: 'Rename', icon: 'pencil', action: () => { void startRename() } }
  const del: MenuEntry = { label: 'Delete', icon: 'trash', danger: true, action: () => { void deleteChat() } }
  // A temporary chat is kept, renamed or deleted; it's moved once it's kept.
  if (c.temporary) {
    out.push({ label: 'Keep chat', icon: 'keep', action: () => { void thenRefocus(sessionsStore.setTemporary(c.id, false)) } }, rename, 'divider', del)
    return out
  }
  const moves = moveItems(c, !!props.side, done => { void thenRefocus(done) })
  if (moves.length) out.push(...moves, 'divider')
  out.push(rename)
  if (me.value.sharing_available === true) out.push({ label: 'Share', icon: 'share', action: () => share.openModal(c.id) })
  if (!c.deprecated) {
    out.push({
      label: 'Make temporary',
      icon: 'timer',
      unavailable: c.shared ? 'Stop sharing first. Shared chats are always saved.' : undefined,
      action: () => { void thenRefocus(sessionsStore.setTemporary(c.id, true)) },
    })
  }
  out.push('divider', del)
  return out
})

defineExpose({ startRename })
</script>

<template>
  <div
    class="chat-row"
    :class="{ active, side, 'in-tab': inTab, deprecated: session.deprecated, renaming }"
  >
    <input
      v-if="renaming"
      ref="input"
      v-model="renameValue"
      class="cr-input"
      aria-label="Chat name"
      maxlength="200"
      @keydown.enter.prevent="submitRename(true)"
      @keydown.esc.stop="cancelRename"
      @blur="submitRename()"
    />
    <button
      v-else
      ref="row"
      type="button"
      class="cr-main"
      :data-id="session.id"
      :aria-current="active ? 'page' : undefined"
      :title="tooltip"
      @click="open"
      @mousedown.middle.prevent
      @auxclick="onAuxClick"
      @contextmenu="onContextMenu"
    >
      <span v-if="side" class="cr-side" aria-hidden="true">↳</span>
      <span class="cr-status"><StatusMarker :state="state" /></span>
      <span class="cr-name">{{ name }}</span>
      <span v-if="side" class="sr-only">, side chat</span>
      <span v-if="session.shared" class="cr-shared" role="img" :aria-label="shareTip" v-tip="shareTip">
        <Icon name="share" :size="12" />
        <span v-if="here" class="cr-here" aria-hidden="true">{{ here }}</span>
      </span>
      <span v-if="session.deprecated" class="sr-only">, deprecated, read-only</span>
      <span class="cr-meta">
        <span v-if="inTab" class="cr-tab" role="img" aria-label="Open in a tab"><Icon name="tab" :size="14" /></span>
        <template v-else-if="session.temporary">
          <span class="cr-left" aria-hidden="true"><TimerIcon :size="11" />{{ left }}</span>
          <span class="sr-only">, temporary chat, deleted in {{ leftLong }}</span>
        </template>
        <span v-else>{{ date }}</span>
      </span>
    </button>
    <div v-if="!renaming" class="cr-actions">
      <ActionMenu ref="menu" :items="items" :label="actionsName" :menu-label="actionsName" />
    </div>
  </div>
</template>

<style scoped>
.chat-row { position: relative; margin-bottom: 1px; }
.cr-main {
  display: flex; align-items: center; gap: 8px;
  width: 100%; height: 28px; padding: 0 10px 0 14px;
  border: none; border-radius: 6px; background: none;
  font: inherit; font-size: 13px; color: var(--text); text-align: left; cursor: pointer;
}
.chat-row.side .cr-main { padding-left: 14px; }
.cr-side { width: 12px; margin-left: 2px; color: var(--text3); font-size: 12px; flex-shrink: 0; text-align: center; }
.cr-status { width: 12px; display: inline-flex; align-items: center; justify-content: center; flex-shrink: 0; }
.cr-name { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.chat-row.in-tab .cr-name { font-weight: 600; }
.chat-row.deprecated .cr-name { opacity: .6; }
.cr-meta { flex-shrink: 0; font-size: 11px; color: var(--text2); display: inline-flex; align-items: center; }
.cr-tab { color: var(--text2); display: inline-flex; }
.cr-left { display: inline-flex; align-items: center; gap: 3px; }
.cr-shared { display: inline-flex; align-items: center; gap: 2px; color: var(--accent); flex-shrink: 0; font-size: 10px; font-weight: 600; }
.cr-here { color: var(--green); }
.cr-main:hover,
.chat-row:has(.am.open) .cr-main { background: var(--hover); }
.chat-row.active .cr-main { background: var(--row-selected); }
.cr-main:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
.cr-input {
  width: 100%; height: 28px; padding: 0 8px; margin: 0;
  border: 1px solid var(--accent); border-radius: 6px;
  background: var(--surface); color: var(--text); font: inherit; font-size: 13px;
}
/* The ⋯ overlays the end of the row, so the name, the one thing people scan
   for, gets the full width. It shows while the row is hovered, holds focus or
   has its menu open. pointer-events: none keeps the hidden button from taking
   clicks meant for the row. */
.cr-actions {
  position: absolute; right: 4px; top: 2px; bottom: 2px;
  display: flex; align-items: center;
  opacity: 0; pointer-events: none; transition: opacity .1s;
  background: var(--hover); border-radius: 5px;
}
.chat-row.active .cr-actions { background: var(--row-selected); }
.cr-actions::before {
  content: ''; position: absolute; right: 100%; top: 0; bottom: 0; width: 20px;
  background: linear-gradient(to right, transparent, var(--hover));
}
.chat-row.active .cr-actions::before { background: linear-gradient(to right, transparent, var(--row-selected)); }
.chat-row:hover .cr-actions,
.chat-row:focus-within .cr-actions,
.cr-actions:has(.am.open) { opacity: 1; pointer-events: auto; }
/* Touch screens have no hover, so the ⋯ always shows there, and the row stops
   short of it. */
@media (pointer: coarse) {
  .cr-main { padding-right: 34px; }
  .cr-actions { opacity: 1; pointer-events: auto; background: none; }
  .cr-actions::before { display: none; }
}
</style>
