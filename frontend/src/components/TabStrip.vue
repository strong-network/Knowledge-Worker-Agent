<!-- Copyright 2026 Citrix Systems, Inc. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

<script setup lang="ts">
// Today, then the open chats as tabs, above everything right of the sidebar.
// Today is pinned: it can't be closed, and its number is what needs the user
// now. A chat's tab shows its state and name; × or a middle click closes it.
// "+" starts a new chat in a new tab, and tabs that don't fit are in "+N".
// With the installed app's title bar hidden, this row is the title bar: its
// empty space moves the window, and it stops short of the window buttons.
//
// The tabs are a tablist: ← and → move between them, Home and End go to the
// ends, Enter or Space shows one and Delete closes a chat's.
import { computed, nextTick, onBeforeUnmount, onMounted, ref } from 'vue'
import { useSessionsStore } from '../stores/sessions'
import { useTabsStore } from '../stores/tabs'
import { useStatusStore, STATE_LABELS } from '../stores/status'
import { useTodayStore } from '../stores/today'
import { refreshTitleBarColor } from '../utils/titleBar'
import { vTip } from '../directives/tip'
import ActionMenu, { type MenuEntry } from './ActionMenu.vue'
import Icon from './Icon.vue'
import StatusMarker from './StatusMarker.vue'

const sessionsStore = useSessionsStore()
const tabs = useTabsStore()
const status = useStatusStore()
const today = useTodayStore()

const TODAY = 'today'
const todayTab = ref<HTMLElement | null>(null)
const todayLabel = computed(() => (today.count ? `Today, ${today.count} need${today.count === 1 ? 's' : ''} you now` : 'Today'))

const MIN_TAB = 110
const strip = ref<HTMLElement | null>(null)
const room = ref(0)
let observer: ResizeObserver | null = null

const nameOf = (id: string) => sessionsStore.sessions.find(s => s.id === id)?.name || 'Untitled'

// As many tabs as fit at their narrowest; the active one always shows, in the
// last place if it would be hidden.
const fits = computed(() => Math.max(1, Math.floor(room.value / MIN_TAB)))
const layout = computed(() => {
  const ids = tabs.ids
  if (ids.length <= fits.value) return { shown: ids, hidden: [] as string[] }
  const n = Math.max(1, fits.value)
  let shown = ids.slice(0, n)
  const active = tabs.active
  if (active && !shown.includes(active)) shown = [...ids.slice(0, n - 1), active]
  return { shown, hidden: ids.filter(id => !shown.includes(id)) }
})

const moreItems = computed<MenuEntry[]>(() =>
  layout.value.hidden.map(id => {
    const st = status.stateOf(id)
    return { label: nameOf(id), description: st ? STATE_LABELS[st] : undefined, action: () => tabs.activate(id) }
  }),
)

// One tab is reached with Tab: the shown one, else Today.
const focusId = computed(() => (tabs.shownId && layout.value.shown.includes(tabs.shownId) ? tabs.shownId : TODAY))

function tabEls(): HTMLElement[] {
  return Array.from(strip.value?.querySelectorAll<HTMLElement>('[role="tab"]') ?? [])
}
async function focusTab(id: string | undefined) {
  await nextTick()
  tabEls().find(el => el.dataset.id === id)?.focus()
}

function onKey(e: KeyboardEvent, id: string) {
  const els = tabEls()
  const i = els.findIndex(el => el.dataset.id === id)
  let to = -1
  switch (e.key) {
    case 'ArrowRight': to = (i + 1) % els.length; break
    case 'ArrowLeft': to = (i - 1 + els.length) % els.length; break
    case 'Home': to = 0; break
    case 'End': to = els.length - 1; break
    case 'Delete': {
      e.preventDefault()
      if (id === TODAY) return
      const ids = layout.value.shown
      const next = ids[ids.indexOf(id) + 1] ?? ids[ids.indexOf(id) - 1]
      void tabs.close(id).then(() => focusTab(next ?? TODAY))
      return
    }
    default: return
  }
  e.preventDefault()
  els[to]?.focus()
}

function onAuxClick(e: MouseEvent, id: string) {
  if (e.button === 1) void tabs.close(id)
}

function measure() {
  const el = strip.value
  if (!el) return
  // What's left for tabs beside Today and "+", room for "+N" and some space to
  // drag the window by.
  const pad = parseFloat(getComputedStyle(el).paddingLeft) + parseFloat(getComputedStyle(el).paddingRight)
  room.value = el.clientWidth - pad - (todayTab.value?.offsetWidth ?? 0) - 32 - 52 - 48
}

onMounted(() => {
  measure()
  observer = new ResizeObserver(measure)
  if (strip.value) observer.observe(strip.value)
  // Today widens with its number.
  if (todayTab.value) observer.observe(todayTab.value)
  refreshTitleBarColor()
})
onBeforeUnmount(() => {
  observer?.disconnect()
  void nextTick(refreshTitleBarColor)
})
</script>

<template>
  <div ref="strip" class="tab-strip">
    <div class="ts-tabs" role="tablist" aria-label="Today and open chats">
      <div ref="todayTab" class="ts-tab ts-today" :class="{ active: tabs.todayShown }" role="presentation">
        <button
          type="button"
          role="tab"
          class="ts-tab-main"
          :data-id="TODAY"
          :aria-selected="tabs.todayShown"
          :tabindex="focusId === TODAY ? 0 : -1"
          :aria-label="todayLabel"
          @click="tabs.showToday()"
          @keydown="onKey($event, TODAY)"
        >
          <Icon name="sun" :size="16" class="ts-sun" />
          <span class="ts-title">Today</span>
          <span v-if="today.count" class="ts-badge" aria-hidden="true">{{ today.count }}</span>
        </button>
      </div>
      <div
        v-for="id in layout.shown"
        :key="id"
        class="ts-tab"
        :class="{ active: tabs.shownId === id }"
        role="presentation"
      >
        <button
          type="button"
          role="tab"
          class="ts-tab-main"
          :data-id="id"
          :aria-selected="tabs.shownId === id"
          :tabindex="focusId === id ? 0 : -1"
          aria-description="Press Delete to close"
          :title="nameOf(id)"
          @click="tabs.activate(id)"
          @mousedown.middle.prevent
          @auxclick="onAuxClick($event, id)"
          @keydown="onKey($event, id)"
        >
          <StatusMarker :state="status.stateOf(id)" />
          <span class="ts-title">{{ nameOf(id) }}</span>
        </button>
        <button
          type="button"
          class="ts-close"
          tabindex="-1"
          :aria-label="`Close ${nameOf(id)}`"
          v-tip="'Close tab'"
          @click="tabs.close(id)"
        >
          <Icon name="close" :size="12" />
        </button>
      </div>
    </div>
    <div class="ts-extra">
      <ActionMenu
        v-if="layout.hidden.length"
        variant="chip"
        :trigger-text="`+${layout.hidden.length}`"
        :label="`${layout.hidden.length} more tabs`"
        menu-label="More tabs"
        tip="More tabs"
        :items="moreItems"
      />
      <button type="button" class="ts-new" aria-label="New chat in a new tab" v-tip="'New tab'" @click="tabs.newTab()">
        <Icon name="plus" :size="16" />
      </button>
    </div>
  </div>
</template>

<style scoped>
.tab-strip {
  display: flex; align-items: flex-end; gap: 4px; flex-shrink: 0;
  height: max(40px, var(--titlebar-height));
  padding: 0 calc(8px + var(--titlebar-right)) 0 8px;
  background: var(--tabstrip-bg);
  border-bottom: 1px solid var(--tabstrip-border);
}
.ts-tabs { display: flex; align-items: flex-end; min-width: 0; flex: 0 1 auto; height: 100%; }
.ts-tab {
  position: relative; display: flex; align-items: center;
  flex: 1 1 220px; min-width: 110px; max-width: 220px; height: 34px;
  border-radius: 8px 8px 0 0; margin-bottom: -1px;
  border: 1px solid transparent; border-bottom: none;
}
/* Today keeps its size and merges into its page, which has the app's background. */
.ts-today { flex: none; min-width: 0; max-width: none; }
.ts-today .ts-tab-main { padding-right: 14px; }
.ts-today.active { background: var(--bg); }
.ts-sun { color: var(--attention); }
.ts-badge {
  display: inline-flex; align-items: center; justify-content: center;
  min-width: 18px; height: 18px; padding: 0 5px; border-radius: 9px;
  background: var(--attention); color: var(--attention-text);
  font-size: 11px; font-weight: 600; line-height: 1;
}
/* A hairline between two resting tabs. */
.ts-tab:not(.active) + .ts-tab:not(.active)::before {
  content: ''; position: absolute; left: -1px; top: 9px; bottom: 9px; width: 1px; background: var(--tabstrip-border);
}
.ts-tab:hover:not(.active) { background: color-mix(in srgb, var(--surface) 55%, transparent); }
.ts-tab.active { background: var(--surface); border-color: var(--tabstrip-border); }
.ts-tab-main {
  display: flex; align-items: center; gap: 8px; flex: 1; min-width: 0; height: 100%;
  padding: 0 4px 0 12px; border: none; background: none; cursor: pointer;
  font: inherit; font-size: 13px; color: var(--text2); text-align: left;
}
.ts-tab.active .ts-tab-main { color: var(--text); font-weight: 500; }
.ts-tab-main:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; border-radius: 6px; }
.ts-title { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.ts-close {
  display: inline-flex; align-items: center; justify-content: center; flex-shrink: 0;
  width: 24px; height: 24px; margin-right: 5px; border: none; border-radius: 5px;
  background: none; color: var(--text2); cursor: pointer;
}
.ts-close:hover { background: var(--hover); color: var(--text); }
.ts-extra { display: flex; align-items: center; gap: 4px; height: 100%; flex-shrink: 0; }
.ts-new {
  display: inline-flex; align-items: center; justify-content: center;
  width: 28px; height: 28px; border: none; border-radius: 6px;
  background: none; color: var(--text2); cursor: pointer;
}
.ts-new:hover { background: var(--hover); color: var(--text); }
.ts-new:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
@media (max-width: 768px) {
  .tab-strip { display: none; }
}
</style>
