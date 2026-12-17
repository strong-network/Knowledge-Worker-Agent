// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

// How a note is described on the Memory page and Today.

import type { MemoryNote } from '../api'

export const KIND_LABELS: Record<MemoryNote['kind'], string> = {
  preference: 'Preference', fact: 'Fact', decision: 'Decision', activity: 'Activity',
}

/**
 * Where a note came from: "Learned from <chat>", "Confirmed from <chat>" (a
 * learned note the user accepted or edited), "You asked" or "You added".
 * Notes learned from several chats name them all ("your recent chats").
 */
export function noteSource(n: MemoryNote, chatName?: (id: string) => string | undefined): string {
  if (n.origin === 'asked') return 'You asked'
  const title = (n.session_id && chatName?.(n.session_id)) || n.chat_title
  if (n.origin === 'user') return n.session_id || n.chat_title ? `Confirmed from ${title || 'a chat'}` : 'You added'
  return title ? `Learned from ${title}` : 'Learned from a chat'
}

/** When a note will be forgotten, such as "Until 22 Feb", or "". */
export function noteUntil(n: MemoryNote): string {
  const t = n.expires_at ? Date.parse(n.expires_at) : NaN
  if (Number.isNaN(t)) return ''
  return `Until ${new Date(t).toLocaleDateString(undefined, { day: 'numeric', month: 'short' })}`
}

/** A note every chat gets: a preference or fact not kept by topic. */
export const isAboutYou = (n: MemoryNote) => (n.kind === 'preference' || n.kind === 'fact') && n.scope !== 'topic'

/** The words that bring a note by topic into a chat. */
export const triggerList = (n: MemoryNote) => n.triggers.split(',').map(t => t.trim()).filter(Boolean)

/** What a proposal would do: change a note, or add one about the user. */
export function proposalText(n: MemoryNote, replaced?: MemoryNote): string {
  if (replaced) return `Proposed change to “${replaced.text}”`
  return n.replaces ? 'Proposed change' : 'Proposed for About you'
}

/** The day a note was kept: the weekday this week, else the date. */
export function noteDay(n: MemoryNote, now = Date.now()): string {
  const t = Date.parse(n.created_at)
  if (Number.isNaN(t)) return ''
  if (now - t < 6 * 86_400_000) return new Date(t).toLocaleDateString(undefined, { weekday: 'short' })
  return new Date(t).toLocaleDateString(undefined, { day: 'numeric', month: 'short' })
}
