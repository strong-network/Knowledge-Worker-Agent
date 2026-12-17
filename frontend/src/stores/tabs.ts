// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

// Session tabs: Today, then the chats open in this window, in order, and the
// active one. The chat on screen is still the sessions store's
// currentSessionId; the tabs follow it. A chat opened from anywhere (the chat
// list, search, a project, a side chat's way back) takes the active tab's
// place unless it's open already, when its tab is activated. "+", Open in new
// tab, Ctrl or Cmd and a click, and a middle click open a new tab instead, and
// so does any chat opened while Today shows.
//
// Today is a tab of its own, not a chat: it shows while the ui store's view is
// 'today', and can't be closed. Closing the last chat shows it.
//
// Each window keeps its own tabs (sessionStorage), and a new window starts
// with the set saved last (localStorage), on Today.

import { defineStore } from 'pinia'
import { computed, ref, watch } from 'vue'
import { useSessionsStore } from './sessions'
import { useUiStore } from './ui'
import { LAST_KEY, WINDOW_KEY, readTabs } from '../utils/savedTabs'

type View = ReturnType<typeof useUiStore>['activeView']

export const useTabsStore = defineStore('tabs', () => {
  const ids = ref<string[]>([])
  const active = ref<string | null>(null)
  let ready = false
  // The next chat opened goes in a new tab after the active one.
  let inNewTab = false
  // Where the active tab was, when its chat went away.
  let slot: number | null = null
  // The view on screen when the open chat last changed.
  let switchedOn: View | null = null

  const sessions = () => useSessionsStore()

  function save() {
    const v = JSON.stringify({ ids: ids.value, active: active.value, today: useUiStore().activeView === 'today' })
    try { sessionStorage.setItem(WINDOW_KEY, v) } catch { /* not remembered */ }
    try { localStorage.setItem(LAST_KEY, v) } catch { /* not remembered */ }
  }

  /** Whether the chat is open in a tab. */
  const isOpen = (id: string) => ids.value.includes(id)
  const openSet = computed(() => new Set(ids.value))

  // A tab is active only while its chat shows, not while another view does.
  const shownId = computed(() => (useUiStore().activeView === 'chat' ? active.value : null))

  /**
   * Restores this window's tabs, or the last saved set, keeping the chats that
   * still exist, and starts following the open chat. Returns the active tab's
   * chat, and whether Today shows instead.
   */
  function start(): { chat: string | null; today: boolean } {
    const store = sessions()
    const exists = new Set(store.sessions.map(s => s.id))
    const saved = readTabs(() => sessionStorage, WINDOW_KEY) ?? readTabs(() => localStorage, LAST_KEY)
    if (saved) {
      ids.value = [...new Set(saved.ids)].filter(id => exists.has(id))
      active.value = saved.active && ids.value.includes(saved.active) ? saved.active : ids.value[0] ?? null
    }
    ready = true
    const ui = useUiStore()
    watch(() => store.currentSessionId, () => { switchedOn = ui.activeView }, { flush: 'sync' })
    watch(() => store.currentSessionId, follow)
    // A chat shown without a tab, such as the last one closed, gets one again.
    watch(() => ui.activeView, (view) => {
      const id = store.currentSessionId
      if (view === 'chat' && id && active.value !== id) follow(id)
      save()
    })
    // A chat that's gone from the list (deleted here or elsewhere, or expired)
    // closes its tab. If it was the active one, the chat opened next takes its
    // place. Only chats that were listed and aren't any more: a chat made since
    // the list loaded, such as a scheduled task's run, isn't in it yet.
    watch(() => store.sessions.map(s => s.id), (now, before) => {
      const here = new Set(now)
      const gone = new Set((before ?? []).filter(id => !here.has(id)))
      if (!ids.value.some(id => gone.has(id))) return
      if (active.value && gone.has(active.value)) {
        slot = ids.value.slice(0, ids.value.indexOf(active.value)).filter(id => !gone.has(id)).length
        active.value = null
      }
      ids.value = ids.value.filter(id => !gone.has(id))
      save()
    })
    return { chat: active.value, today: ui.activeView === 'today' }
  }

  function follow(id: string | null) {
    if (!ready || !id) return
    // While Today shows, the active tab isn't on screen, so nothing takes its
    // place.
    const fromToday = switchedOn === 'today'
    switchedOn = null
    const at = active.value ? ids.value.indexOf(active.value) : -1
    if (ids.value.includes(id)) {
      // Already open.
    } else if (at < 0 && slot !== null) {
      ids.value.splice(Math.min(slot, ids.value.length), 0, id)
    } else if (at < 0) {
      ids.value.push(id)
    } else if (inNewTab || fromToday) {
      ids.value.splice(at + 1, 0, id)
    } else {
      ids.value.splice(at, 1, id)
    }
    inNewTab = false
    slot = null
    active.value = id
    save()
  }

  /** Shows a tab's chat. */
  function activate(id: string) {
    useUiStore().showChat()
    if (sessions().currentSessionId !== id) void sessions().switchSession(id)
    else if (active.value !== id) follow(id)
  }

  /** Opens a chat in a new tab after the active one, or goes to its tab. */
  function openInNewTab(id: string) {
    useUiStore().showChat()
    if (isOpen(id)) { activate(id); return }
    inNewTab = true
    if (sessions().currentSessionId === id) follow(id)
    else void sessions().switchSession(id)
  }

  /** Starts a new chat in a new tab at the end. Returns whether it did. */
  async function newTab(): Promise<boolean> {
    const ui = useUiStore()
    const view = ui.activeView
    ui.showChat()
    const was = active.value
    const last = ids.value[ids.value.length - 1]
    if (last && last !== active.value) active.value = last
    inNewTab = true
    try {
      await sessions().createSession({ name: 'New chat' })
      return true
    } catch (e) {
      inNewTab = false
      active.value = was
      if (view === 'today') ui.openToday()
      console.error('Failed to create session:', e)
      ;(window as any).showToast?.("Couldn't start a new chat. Try again.")
      return false
    }
  }

  /**
   * Closes a tab. Its neighbour to the right, else to the left, takes over if it
   * was active, behind Today if Today shows. The last one gives way to Today.
   */
  async function close(id: string) {
    const i = ids.value.indexOf(id)
    if (i < 0) return
    const ui = useUiStore()
    ids.value.splice(i, 1)
    if (!ids.value.length) {
      active.value = null
      sessions().leaveChat()
      ui.openToday()
    } else if (active.value === id) {
      const next = ids.value[i] ?? ids.value[i - 1]
      active.value = next
      if (ui.activeView === 'today') void sessions().switchSession(next)
      else activate(next)
    }
    save()
  }

  /** Shows Today. */
  function showToday() {
    useUiStore().openToday()
  }

  /** Whether Today shows. */
  const todayShown = computed(() => useUiStore().activeView === 'today')

  /**
   * Takes a chat that's about to go out of the tabs, without showing anything.
   * Returns the tab that takes over if it was active.
   */
  function drop(id: string): string | undefined {
    const i = ids.value.indexOf(id)
    if (i < 0) return undefined
    ids.value.splice(i, 1)
    let next: string | undefined
    if (active.value === id) {
      next = ids.value[i] ?? ids.value[i - 1]
      active.value = next ?? null
    }
    save()
    return next
  }

  return {
    ids, active, shownId, openSet, todayShown, isOpen, start, activate, openInNewTab, newTab, close, drop, showToday,
  }
})
