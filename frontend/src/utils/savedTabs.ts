// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

// The tabs as saved: each window's own (sessionStorage), and the set saved
// last (localStorage), which a new window starts with.

export const WINDOW_KEY = 'kwaTabs'
export const LAST_KEY = 'kwaTabsLast'

export interface SavedTabs {
  ids: string[]
  active: string | null
  // Today showed, rather than the active chat.
  today: boolean
}

export function readTabs(store: () => Storage, key: string): SavedTabs | null {
  try {
    const raw = store().getItem(key)
    if (!raw) return null
    const v = JSON.parse(raw)
    const ids = Array.isArray(v.ids) ? v.ids.filter((x: unknown): x is string => typeof x === 'string') : []
    return { ids, active: typeof v.active === 'string' ? v.active : null, today: v.today === true }
  } catch {
    return null
  }
}

/** Whether this window starts on Today: a new window does; a reload keeps what showed. */
export function startsOnToday(): boolean {
  const own = readTabs(() => sessionStorage, WINDOW_KEY)
  return own ? own.today : true
}
