// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

// The notes kept about the user: the list for the Memory page and Today, the
// switch, and each chat's Remembered and Forgot rows. Changes take effect at
// once; deleting offers Undo.

import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import * as api from '../api'
import type { LearnState, MemoryChange, MemoryNote, MicrosoftProfileState } from '../api'
import { track } from '../analytics'
import { ageDays, noteOrigin, type NoteAction } from '../analytics/events'

function counted(action: NoteAction, n: Pick<MemoryNote, 'origin' | 'created_at'>) {
  track('memory_note_changed', { action, origin: noteOrigin(n.origin), age_days: ageDays(n.created_at) })
}

/** A note shown in a chat, under the turn that kept or forgot it. */
export interface ChatNote { note: MemoryNote; turnId: string; action: 'remembered' | 'forgot' }

const SHOWN = new Set<MemoryNote['state']>(['active', 'proposed'])

export const useMemoryStore = defineStore('memory', () => {
  const notes = ref<MemoryNote[]>([])
  const available = ref(true)
  const on = ref(true)
  const tools = ref(false)
  const loaded = ref(false)
  const byChat = ref<Record<string, ChatNote[]>>({})
  // How many notes and reminders a chat has had, for the share dialog.
  const used = ref<Record<string, number>>({})
  const history = ref<MemoryChange[]>([])
  const microsoft = ref<MicrosoftProfileState>({ available: false, use: true })
  const learn = ref<LearnState>({ state: '', offered: false, days: 30 })
  let learnTimer: number | undefined

  async function load() {
    try {
      const d = await api.fetchMemory()
      notes.value = d.notes
      available.value = d.available
      on.value = d.on
      tools.value = d.tools
      microsoft.value = d.microsoft
      learn.value = d.learn
      loaded.value = true
      if (d.learn.state === 'running') followLearning()
    } catch {
      /* the page shows what it has */
    }
  }

  async function loadChat(sessionId: string) {
    try {
      const d = await api.fetchChatMemory(sessionId)
      used.value = { ...used.value, [sessionId]: d.used }
      const live = (byChat.value[sessionId] || []).filter(x => x.action === 'forgot')
      const kept = d.notes.filter(n => n.turn_id).map(n => ({ note: n, turnId: n.turn_id!, action: 'remembered' as const }))
      byChat.value = { ...byChat.value, [sessionId]: [...kept, ...live] }
    } catch {
      /* the rows stay as they were */
    }
  }

  // A changed note, wherever it shows.
  function put(n: MemoryNote) {
    const rest = notes.value.filter(x => x.id !== n.id)
    notes.value = SHOWN.has(n.state) ? [n, ...rest] : rest
    for (const [sid, list] of Object.entries(byChat.value)) {
      if (list.some(x => x.note.id === n.id)) {
        byChat.value = { ...byChat.value, [sid]: list.map(x => (x.note.id === n.id ? { ...x, note: n } : x)) }
      }
    }
  }

  /** The agent kept or forgot a note in a chat's turn. */
  function noteChanged(sessionId: string, action: 'remembered' | 'forgot', note: MemoryNote, turnId: string) {
    put(note)
    const list = (byChat.value[sessionId] || []).filter(x => !(x.note.id === note.id && x.action === action))
    byChat.value = { ...byChat.value, [sessionId]: [...list, { note, turnId, action }] }
  }

  function fail(e: unknown, fallback: string) {
    ;(window as any).showToast?.(e instanceof Error && e.message ? e.message : fallback)
  }

  async function add(note: api.MemoryNoteChange & { kind: MemoryNote['kind']; text: string }): Promise<boolean> {
    try {
      const n = await api.addMemoryNote(note)
      put(n)
      counted('added', n)
      return true
    } catch (e) {
      fail(e, "Couldn't save the note. Try again.")
      return false
    }
  }

  async function edit(n: MemoryNote, change: api.MemoryNoteChange): Promise<boolean> {
    try {
      put(await api.editMemoryNote(n.id, change))
      counted('edited', n)
      return true
    } catch (e) {
      fail(e, "Couldn't save the note. Try again.")
      return false
    }
  }

  async function remove(n: MemoryNote, message = 'Note forgotten', action: NoteAction = 'forgotten') {
    try {
      const gone = await api.deleteMemoryNote(n.id)
      put(gone)
      counted(action, n)
      ;(window as any).showToast?.(message, undefined, { label: 'Undo', run: () => void restore(gone) })
    } catch (e) {
      fail(e, "Couldn't forget the note. Try again.")
    }
  }

  async function restore(n: MemoryNote) {
    try {
      put(await api.restoreMemoryNote(n.id))
    } catch (e) {
      fail(e, "Couldn't bring the note back. Try again.")
    }
  }

  async function setOn(value: boolean) {
    const was = on.value
    on.value = value
    try {
      on.value = await api.setMemoryOn(value)
      track('memory_switched', { on: on.value })
    } catch (e) {
      on.value = was
      fail(e, "Couldn't change the setting. Try again.")
    }
  }

  async function accept(n: MemoryNote) {
    try {
      const next = await api.acceptMemoryNote(n.id)
      put(next)
      counted('accepted', n)
      if (n.replaces) {
        notes.value = notes.value.filter(x => x.id !== n.replaces)
      }
    } catch (e) {
      fail(e, "Couldn't accept the change. Try again.")
    }
  }

  async function dismiss(n: MemoryNote) {
    try {
      put(await api.dismissMemoryNote(n.id))
      counted('dismissed', n)
    } catch (e) {
      fail(e, "Couldn't dismiss the change. Try again.")
    }
  }

  async function loadHistory() {
    try {
      history.value = await api.fetchMemoryHistory()
    } catch {
      /* the page shows what it has */
    }
  }

  async function undoChange(c: MemoryChange) {
    try {
      await api.undoMemoryChange(c.id)
      if (c.note) counted('undone', c.note)
      await Promise.all([load(), loadHistory()])
    } catch (e) {
      fail(e, "Couldn't undo the change. Try again.")
    }
  }

  async function setMicrosoft(use: boolean) {
    const before = microsoft.value
    microsoft.value = { ...before, use }
    try {
      microsoft.value = await api.setMicrosoftProfile(use)
      // Read in the background: shown on the next load.
      if (use) window.setTimeout(() => void load(), 4000)
    } catch (e) {
      microsoft.value = before
      fail(e, "Couldn't change the setting. Try again.")
    }
  }

  /** Starts learning from past chats, and follows it until it ends. */
  async function startLearning() {
    try {
      learn.value = await api.startLearning()
      followLearning()
    } catch (e) {
      fail(e, "Couldn't start learning from your chats. Try again.")
    }
  }

  function followLearning() {
    window.clearTimeout(learnTimer)
    learnTimer = window.setTimeout(async () => {
      try {
        learn.value = await api.fetchLearning()
      } catch {
        /* the next look tries again */
      }
      if (learn.value.state === 'running') followLearning()
      else void Promise.all([load(), loadHistory()])
    }, 2500)
  }

  async function forgetAll(): Promise<boolean> {
    try {
      await api.forgetAllMemory()
      notes.value = []
      byChat.value = {}
      return true
    } catch (e) {
      fail(e, "Couldn't forget everything. Try again.")
      return false
    }
  }

  // Notes from the last 7 days, proposals first, then newest first, for Today.
  const recent = computed(() => {
    const since = Date.now() - 7 * 86_400_000
    return notes.value
      .filter(n => (n.state === 'active' || n.state === 'proposed') && Date.parse(n.created_at) >= since)
      .sort((a, b) => (a.state === 'proposed' ? 0 : 1) - (b.state === 'proposed' ? 0 : 1) || Date.parse(b.created_at) - Date.parse(a.created_at))
  })
  const proposals = computed(() => notes.value.filter(n => n.state === 'proposed'))
  const byId = (id: number | undefined) => notes.value.find(n => n.id === id)

  return {
    notes, available, on, tools, loaded, byChat, used, recent, proposals, history, byId, microsoft, learn,
    setMicrosoft, startLearning,
    load, loadChat, noteChanged, add, edit, remove, restore, setOn, forgetAll,
    accept, dismiss, loadHistory, undoChange,
  }
})
