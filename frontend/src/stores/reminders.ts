// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

// The reminders the user asked the agent for: the open ones for Today, each
// chat's for its Reminder set rows, and changes with Undo. A reminder that
// comes due notifies once, from the one window that claims it on the server.
// The browser's time zone is the owner's: saved at start and when it changes.

import { defineStore } from 'pinia'
import { ref } from 'vue'
import * as api from '../api'
import type { OutlookStatus, Reminder, ReminderAction } from '../api'
import { useNotifications } from '../composables/useNotifications'
import { track } from '../analytics'
import type { ReminderChange } from '../analytics/events'

// The changes a person makes that usage analytics counts; Undo isn't one.
const TRACKED: Partial<Record<ReminderAction, ReminderChange>> = {
  done: 'done', snooze: 'snoozed', move: 'snoozed', edit: 'edited', cancel: 'deleted',
}

const POLL_MS = 30_000
// A reminder that came due longer ago than this shows on Today without a notice.
const NOTICE_WINDOW_MS = 15 * 60_000

const OPEN = new Set<Reminder['state']>(['pending', 'due', 'snoozed'])

function timeZone(): string {
  try { return Intl.DateTimeFormat().resolvedOptions().timeZone || '' } catch { return '' }
}

export const useRemindersStore = defineStore('reminders', () => {
  const open = ref<Reminder[]>([])
  // A reminder was ever added: Today's examples go once one was.
  const used = ref(false)
  // The recall server is on, so the agent can add them.
  const tools = ref(false)
  const loaded = ref(false)
  const byChat = ref<Record<string, Reminder[]>>({})
  // Whether reminders can go to Outlook: followed with the reminders, since
  // the connector can be turned on or off meanwhile.
  const outlook = ref<OutlookStatus>({ available: false, setting: '' })
  let started = false
  let timer: number | undefined
  let savedZone = ''

  async function load() {
    try {
      const [d, o] = await Promise.all([api.fetchReminders(), api.fetchOutlook().catch(() => outlook.value)])
      outlook.value = o
      open.value = d.reminders
      used.value = d.used
      tools.value = d.tools
      loaded.value = true
      void notifyDue()
    } catch {
      /* the next poll tries again */
    }
  }

  async function loadChat(sessionId: string) {
    try {
      byChat.value = { ...byChat.value, [sessionId]: await api.fetchChatReminders(sessionId) }
    } catch {
      /* the rows stay as they were */
    }
  }

  // A changed reminder, wherever it shows.
  function put(r: Reminder) {
    const rest = open.value.filter(x => x.id !== r.id)
    open.value = OPEN.has(r.state) ? [...rest, r] : rest
    if (r.session_id) {
      const list = byChat.value[r.session_id] || []
      const i = list.findIndex(x => x.id === r.id)
      const next = i < 0 ? [...list, r] : list.map(x => (x.id === r.id ? r : x))
      byChat.value = { ...byChat.value, [r.session_id]: next }
    }
  }

  /** A reminder the agent just added, from its turn's frame. */
  function noteSet(r: Reminder) {
    used.value = true
    put(r)
  }

  /**
   * Changes a reminder at once. With a message, a toast says so and offers
   * Undo. Returns the reminder as it is now, or null when it failed.
   */
  async function change(
    r: Reminder,
    action: ReminderAction,
    detail: { remind_at?: string; text?: string; repeat?: string } = {},
    message?: string | ((next: Reminder) => string),
  ): Promise<Reminder | null> {
    try {
      const next = await api.updateReminder(r.id, action, detail)
      put(next)
      const tracked = TRACKED[action]
      if (tracked) track('reminder_changed', { action: tracked })
      const text = typeof message === 'function' ? message(next) : message
      if (text) (window as any).showToast?.(text, undefined, { label: 'Undo', run: () => void undo(next) })
      return next
    } catch (e) {
      ;(window as any).showToast?.(e instanceof Error && e.message ? e.message : "Couldn't change the reminder. Try again.")
      return null
    }
  }

  /** The user's answer about Outlook for one reminder, and the setting when it sets that too. */
  async function answerOutlook(r: Reminder, add: boolean, setting?: OutlookStatus['setting']) {
    try {
      const d = await api.answerOutlook(r.id, add, setting)
      put(d.reminder)
      const choice = setting === 'always' || setting === 'never' ? setting : add ? 'this_one' : 'not_this_one'
      track('reminder_outlook_chosen', { choice, from: 'chat' })
      outlook.value = d.outlook
      if (d.reminder.outlook_error) (window as any).showToast?.(`Couldn't add it to Outlook: ${d.reminder.outlook_error}`)
    } catch (e) {
      ;(window as any).showToast?.(e instanceof Error && e.message ? e.message : "Couldn't add it to Outlook. Try again.")
    }
  }

  async function setOutlook(setting: OutlookStatus['setting']) {
    const before = outlook.value
    outlook.value = { ...before, setting }
    try {
      outlook.value = await api.setOutlookSetting(setting)
      if (setting) track('reminder_outlook_chosen', { choice: setting, from: 'today' })
    } catch {
      outlook.value = before
      ;(window as any).showToast?.("Couldn't change the setting. Try again.")
    }
  }

  async function undo(r: Reminder) {
    try {
      put(await api.updateReminder(r.id, 'restore'))
    } catch {
      ;(window as any).showToast?.("Couldn't undo that. Try again.")
    }
  }

  // Reminders that just came due: each notifies once, in the window that
  // claims it first.
  async function notifyDue() {
    const now = Date.now()
    for (const r of open.value) {
      if (r.state !== 'due' || r.notified_at) continue
      const at = Date.parse(r.remind_at)
      if (!(at <= now && now - at < NOTICE_WINDOW_MS)) continue
      try {
        if (await api.claimReminderNotice(r.id)) {
          r.notified_at = new Date().toISOString()
          useNotifications().notify('Reminder', r.text, { toast: true })
        }
      } catch {
        /* the next poll tries again */
      }
    }
  }

  async function saveZone() {
    const zone = timeZone()
    if (!zone || zone === savedZone) return
    try {
      await api.saveTimeZone(zone)
      savedZone = zone
    } catch {
      /* the next poll tries again */
    }
  }

  function schedule() {
    window.clearTimeout(timer)
    if (document.hidden) return
    timer = window.setTimeout(async () => {
      await saveZone()
      await load()
      schedule()
    }, POLL_MS)
  }

  /** Saves the time zone and follows the reminders while the page shows. */
  function start() {
    if (started) return
    started = true
    void saveZone().then(load).then(schedule)
    document.addEventListener('visibilitychange', () => {
      if (document.hidden) { window.clearTimeout(timer); return }
      void saveZone().then(load).then(schedule)
    })
  }

  return { open, used, tools, loaded, byChat, outlook, start, load, loadChat, noteSet, change, undo, answerOutlook, setOutlook }
})
