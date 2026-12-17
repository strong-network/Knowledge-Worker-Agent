// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

// What the Today page shows, and the number on its tab: due and overdue
// reminders, chats waiting for the user and missed scheduled runs (Do now),
// results not seen yet (Ready to review), reminders in the next 7 days (Coming
// up) and today's scheduled runs. All of it is what KWA already knows;
// nothing asks a model. "Today" is the browser's day, which turns at its
// midnight and when its time zone changes.

import { defineStore } from 'pinia'
import { computed, ref, watch } from 'vue'
import * as api from '../api'
import type { Reminder, TaskRun } from '../api'
import { useSessionsStore } from './sessions'
import { useStatusStore, type ChatWait } from './status'
import { useScheduledTasksStore } from './scheduledTasks'
import { useRemindersStore } from './reminders'
import { useMemoryStore } from './memory'

/** A row under Do now: a reminder, a chat waiting for the user, or a task's missed run. */
export type NeedItem =
  | { kind: 'reminder'; id: string; title: string; since: number; reminder: Reminder }
  | { kind: 'chat'; id: string; title: string; since: number; wait?: ChatWait }
  | { kind: 'missed'; id: string; title: string; since: number }

/** A chat with a result this browser hasn't shown. */
export interface ReviewItem { id: string; title: string; at: number }

/** A row under Scheduled today. Times are this browser's milliseconds. */
export interface ScheduledItem {
  key: string
  taskId: string
  name: string
  at: number
  state: 'upcoming' | 'running' | 'succeeded' | 'failed'
  sessionId?: string
  runId?: string
}

const TICK_MS = 30_000
const REFRESH_MS = 60_000
// While a run is going or one is due.
const BUSY_REFRESH_MS = 15_000

/** The server's times: RFC 3339, or SQLite's timestamps, which are UTC. */
export function serverTime(s: string | undefined): number {
  if (!s) return NaN
  return Date.parse(/^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d$/.test(s) ? `${s.replace(' ', 'T')}Z` : s)
}

function timeZone(): string {
  try { return Intl.DateTimeFormat().resolvedOptions().timeZone || '' } catch { return '' }
}

export const useTodayStore = defineStore('today', () => {
  const sessions = useSessionsStore()
  const status = useStatusStore()
  const tasks = useScheduledTasksStore()
  const reminders = useRemindersStore()

  const now = ref(Date.now())
  const zone = ref(timeZone())
  const runs = ref<TaskRun[]>([])
  const scheduledLoaded = ref(false)
  let started = false
  let refreshTimer: number | undefined

  // The zone is read so a change of it counts, even within a tick.
  const dayStart = computed(() => {
    void zone.value
    const d = new Date(now.value)
    d.setHours(0, 0, 0, 0)
    return d.getTime()
  })
  const dayEnd = computed(() => {
    const d = new Date(dayStart.value)
    d.setDate(d.getDate() + 1)
    return d.getTime()
  })
  const day = computed(() => `${zone.value} ${dayStart.value}`)

  const titleOf = (s: { name?: string }) => s.name || 'Untitled'
  const lastActive = (s: { id: string; activity_at?: string; updated_at: string }) =>
    status.activityOf(s.id) ?? serverTime(s.activity_at || s.updated_at)

  const waitingChats = computed<NeedItem[]>(() =>
    sessions.sessions
      .filter(s => status.stateOf(s.id) === 'waiting')
      .map(s => ({ kind: 'chat' as const, id: s.id, title: titleOf(s), since: lastActive(s), wait: status.waitOf(s.id) })),
  )
  const missedRuns = computed<NeedItem[]>(() =>
    tasks.pendingTasks.map(t => ({ kind: 'missed' as const, id: t.id, title: t.name, since: serverTime(t.pending_catchup_at) })),
  )
  const dueReminders = computed<NeedItem[]>(() =>
    reminders.open
      .filter(r => r.state === 'due' || Date.parse(r.remind_at) <= now.value)
      .map(r => ({ kind: 'reminder' as const, id: r.id, title: r.text, since: Date.parse(r.remind_at), reminder: r })),
  )
  // Longest waiting first.
  const doNow = computed<NeedItem[]>(() =>
    [...dueReminders.value, ...waitingChats.value, ...missedRuns.value].sort((a, b) => (a.since || 0) - (b.since || 0)),
  )
  // Reminders later today and in the next 7 days, by time.
  const comingUp = computed<Reminder[]>(() => {
    const until = new Date(dayStart.value)
    until.setDate(until.getDate() + 8)
    return reminders.open
      .filter(r => r.state !== 'due' && Date.parse(r.remind_at) > now.value && Date.parse(r.remind_at) < until.getTime())
      .sort((a, b) => Date.parse(a.remind_at) - Date.parse(b.remind_at))
  })
  // Newest first.
  const review = computed<ReviewItem[]>(() =>
    sessions.sessions
      .filter(s => status.stateOf(s.id) === 'new')
      .map(s => ({ id: s.id, title: titleOf(s), at: lastActive(s) }))
      .sort((a, b) => (b.at || 0) - (a.at || 0)),
  )

  // Today's runs, then the occurrences still to come today. A task runs at
  // most once a day on its schedule; a missed run is under Do now instead.
  const scheduled = computed<ScheduledItem[]>(() => {
    const byTask = new Map(tasks.tasks.map(t => [t.id, t]))
    const ran = new Set<string>()
    const out: ScheduledItem[] = []
    for (const r of runs.value) {
      const t = byTask.get(r.task_id)
      if (!t) continue
      const due = serverTime(r.scheduled_for)
      ran.add(`${r.task_id} ${due}`)
      const at = due >= dayStart.value && due < dayEnd.value ? due : serverTime(r.created_at)
      const state = r.status === 'running' ? 'running' : r.status === 'failed' ? 'failed' : 'succeeded'
      out.push({ key: r.id, taskId: t.id, name: t.name, at, state, sessionId: r.session_id || undefined, runId: r.id })
    }
    for (const t of tasks.tasks) {
      if (!t.enabled || t.pending_catchup_at) continue
      const next = serverTime(t.next_run_at)
      if (!(next >= dayStart.value && next < dayEnd.value) || ran.has(`${t.id} ${next}`)) continue
      out.push({ key: `next-${t.id}`, taskId: t.id, name: t.name, at: next, state: 'upcoming' })
    }
    return out.sort((a, b) => a.at - b.at)
  })

  /** The number on Today's tab: everything under Do now. */
  const count = computed(() => doNow.value.length)
  const loaded = computed(() => status.loaded && scheduledLoaded.value && reminders.loaded)

  // Memory comes along: KWA learns in the background, with no chat to say so.
  async function loadScheduled() {
    try {
      const [, , r] = await Promise.all([
        tasks.loadTasks(),
        useMemoryStore().load(),
        api.fetchScheduledRunsBetween(new Date(dayStart.value), new Date(dayEnd.value)),
      ])
      runs.value = r
    } catch {
      /* the next refresh tries again */
    } finally {
      scheduledLoaded.value = true
    }
  }

  function scheduleRefresh() {
    window.clearTimeout(refreshTimer)
    if (document.hidden) return
    const busy = scheduled.value.some(x => x.state === 'running' || (x.state === 'upcoming' && x.at <= now.value))
    refreshTimer = window.setTimeout(async () => {
      await loadScheduled()
      scheduleRefresh()
    }, busy ? BUSY_REFRESH_MS : REFRESH_MS)
  }

  /** Loads again soon, for a run just started or a decision just made. */
  function refreshSoon() {
    window.setTimeout(() => { void loadScheduled() }, 1500)
  }

  function tick() {
    now.value = Date.now()
    zone.value = timeZone()
  }

  /** Starts following the day, the tasks and their runs while the page shows. */
  function start() {
    if (started) return
    started = true
    void loadScheduled().then(scheduleRefresh)
    window.setInterval(tick, TICK_MS)
    // A new day, here or after a change of time zone.
    watch(day, () => { void loadScheduled() })
    document.addEventListener('visibilitychange', () => {
      if (document.hidden) { window.clearTimeout(refreshTimer); return }
      tick()
      void loadScheduled().then(scheduleRefresh)
    })
  }

  return { now, dayStart, doNow, review, comingUp, scheduled, count, loaded, start, refreshSoon }
})
