// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

// Each chat's state, for the markers on tabs and in the chat list. One at a
// time, by priority: waiting for the user (a question or a sign-in), running,
// or a new result this browser hasn't shown yet. The server says which turns
// run or wait in any chat; this tab adds the turns it follows itself.
//
// "New result" compares a chat's last activity with when this browser last
// showed it. In a browser that has never looked, every chat counts as seen,
// so the markers start clean. After that, a chat first heard of, such as a
// scheduled run's from overnight, is new if something happened in it since
// this browser last looked and the assistant has replied there.

import { defineStore } from 'pinia'
import { ref, watch } from 'vue'
import * as api from '../api'
import { useChatStore } from './chat'
import { useSessionsStore } from './sessions'
import { useUiStore } from './ui'

export type ChatState = 'waiting' | 'running' | 'new' | null

/** What a waiting chat waits for, when the server knows. */
export interface ChatWait { question?: string; signIn?: string }

export const STATE_LABELS: Record<Exclude<ChatState, null>, string> = {
  waiting: 'Needs your input',
  running: 'Working',
  new: 'New result',
}

const SEEN_KEY = 'kwaChatSeen'
// When this browser last heard from the server, in its unix seconds.
const LOOKED_KEY = 'kwaChatLooked'
const POLL_MS = 5000

function readSeen(): Record<string, number> {
  try {
    const v = JSON.parse(localStorage.getItem(SEEN_KEY) || '{}')
    return v && typeof v === 'object' ? v : {}
  } catch {
    return {}
  }
}

export const useStatusStore = defineStore('status', () => {
  const running = ref(new Set<string>())
  const waiting = ref(new Set<string>())
  const waits = ref(new Map<string, ChatWait>())
  // The first poll has answered.
  const loaded = ref(false)
  // Last activity per chat, in unix seconds, and when this browser last showed it.
  const activity = ref(new Map<string, number>())
  const seen = ref<Record<string, number>>(readSeen())
  let since = 0
  let timer: number | undefined
  let started = false
  // The server's clock less this browser's, in ms: activity times are the server's.
  let offset = 0
  const serverNow = () => Math.floor((Date.now() + offset) / 1000)

  // Other windows of this browser save the map too: each keeps the later time
  // of the two for a chat, so neither undoes what the other has shown.
  function merge(other: Record<string, number>): Record<string, number> {
    const out = { ...seen.value }
    for (const [id, at] of Object.entries(other)) {
      if (typeof at === 'number' && at > (out[id] ?? 0)) out[id] = at
    }
    return out
  }

  function saveSeen() {
    const here = new Set(useSessionsStore().sessions.map(s => s.id))
    const all = merge(readSeen())
    const kept: Record<string, number> = {}
    for (const [id, at] of Object.entries(all)) if (here.has(id)) kept[id] = at
    seen.value = kept
    try { localStorage.setItem(SEEN_KEY, JSON.stringify(kept)) } catch { /* not remembered */ }
  }

  // The chat on screen, if the page is.
  function shownChat(): string | null {
    if (typeof document !== 'undefined' && document.hidden) return null
    return useUiStore().activeView === 'chat' ? useSessionsStore().currentSessionId : null
  }

  // Everything in a chat up to now has been on screen.
  function markSeen(id: string | null) {
    if (!id) return
    const at = Math.max(serverNow(), activity.value.get(id) ?? 0)
    if ((seen.value[id] ?? 0) < at) {
      seen.value = { ...seen.value, [id]: at }
      saveSeen()
    }
  }

  function readLooked(): number {
    try { return Number(localStorage.getItem(LOOKED_KEY)) || 0 } catch { return 0 }
  }

  // Chats reloaded for already: one that never lists isn't reloaded for again.
  const listedFor = new Set<string>()

  async function poll() {
    try {
      const looked = readLooked()
      const { now, sessions } = await api.fetchChatActivity(since)
      if (now) offset = now * 1000 - Date.now()
      const first = since === 0
      const nextRunning = new Set<string>()
      const nextWaiting = new Set<string>()
      const nextWaits = new Map<string, ChatWait>()
      const acts = new Map(activity.value)
      let unseen = false
      const store = useSessionsStore()
      // Chats made elsewhere, such as scheduled runs, join the list.
      const unknown = sessions.filter(a => a.activity_at && !listedFor.has(a.session_id) && !store.sessions.some(x => x.id === a.session_id))
      if (unknown.length) {
        unknown.forEach(a => listedFor.add(a.session_id))
        await store.loadSessions().catch(() => {})
      }
      for (const a of sessions) {
        if (a.running) nextRunning.add(a.session_id)
        if (a.waiting) {
          nextWaiting.add(a.session_id)
          nextWaits.set(a.session_id, { question: a.question || undefined, signIn: a.sign_in || undefined })
        }
        if (!a.activity_at) continue
        acts.set(a.session_id, a.activity_at)
        if (seen.value[a.session_id] === undefined) {
          const result = looked > 0 && a.activity_at >= looked && !!a.replied
          seen.value[a.session_id] = result ? looked : a.activity_at
          unseen = true
        }
        // The chat list sorts by it.
        const s = store.sessions.find(x => x.id === a.session_id)
        const iso = new Date(a.activity_at * 1000).toISOString()
        if (s && s.activity_at !== iso && Date.parse(s.activity_at || '') < a.activity_at * 1000) s.activity_at = iso
      }
      activity.value = acts
      running.value = nextRunning
      waiting.value = nextWaiting
      waits.value = nextWaits
      loaded.value = true
      // A little overlap, for activity written in the second the last poll ran.
      since = Math.max(1, now - 2)
      if (first || unseen) saveSeen()
      try { localStorage.setItem(LOOKED_KEY, String(now)) } catch { /* not remembered */ }
      markSeen(shownChat())
    } catch {
      /* the next poll tries again */
    }
  }

  function schedule() {
    window.clearTimeout(timer)
    if (document.hidden) return
    timer = window.setTimeout(async () => { await poll(); schedule() }, POLL_MS)
  }

  /** Starts following every chat's state while the page shows. */
  function start() {
    if (started) return
    started = true
    void poll().then(schedule)
    const ui = useUiStore()
    document.addEventListener('visibilitychange', () => {
      if (document.hidden) {
        window.clearTimeout(timer)
        // The chat was on screen until now, unless another view was.
        if (ui.activeView === 'chat') markSeen(useSessionsStore().currentSessionId)
        return
      }
      void poll().then(schedule)
    })
    window.addEventListener('storage', (e) => {
      if (e.key === SEEN_KEY) seen.value = merge(readSeen())
    })
    // Leaving a chat, for another or for another view, means it was seen.
    watch(() => [useSessionsStore().currentSessionId, ui.activeView] as const, (_, [was, view]) => {
      if (view === 'chat') markSeen(was)
    })
  }

  /** What a chat's marker shows. */
  function stateOf(id: string): ChatState {
    const chat = useChatStore()
    if (waiting.value.has(id) || chat.hasQuestion(id)) return 'waiting'
    if (running.value.has(id) || chat.isStreamingSession(id)) return 'running'
    const at = activity.value.get(id)
    if (at !== undefined && at > (seen.value[id] ?? at) && id !== shownChat()) return 'new'
    return null
  }

  /** What a waiting chat waits for. */
  function waitOf(id: string): ChatWait | undefined {
    return waits.value.get(id)
  }

  /** A chat's last activity, in this browser's milliseconds. */
  function activityOf(id: string): number | undefined {
    const at = activity.value.get(id)
    return at === undefined ? undefined : at * 1000 - offset
  }

  return { start, stateOf, waitOf, activityOf, loaded, markSeen, poll }
})
