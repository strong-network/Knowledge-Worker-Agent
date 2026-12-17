// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

// The Move items of a chat's menu, in the chat list and in the chat header:
// Move to Starred, Move to folder ▸ and Move to Recent, each shown only where
// it would move the chat. Temporary chats and side chats have none.

import type { MenuEntry } from '../components/ActionMenu.vue'
import type { Session } from '../api'
import { useFoldersStore, STARRED, RECENT, colorVar } from '../stores/folders'

export function moveItems(c: Session, isSide: boolean, then: (done: Promise<unknown>) => void = () => {}): MenuEntry[] {
  if (c.temporary || isSide) return []
  const folders = useFoldersStore()
  const place = folders.placeOf(c)
  const out: MenuEntry[] = []
  if (place !== STARRED) out.push({ label: 'Move to Starred', icon: 'star', iconClass: 'kwa-star', action: () => then(folders.move(c.id, STARRED)) })
  const own: MenuEntry[] = folders.foldersByName.map(f => ({
    label: f.name,
    swatch: colorVar(f.color),
    checked: place === f.id,
    action: () => { if (place !== f.id) then(folders.move(c.id, f.id)) },
  }))
  out.push({
    label: 'Move to folder',
    icon: 'folder',
    children: [...own, ...(own.length ? ['divider' as const] : []), { label: 'New folder…', icon: 'plus', action: () => folders.requestNewFolder(c.id) }],
  })
  if (place !== RECENT) out.push({ label: 'Move to Recent', icon: 'clock', action: () => then(folders.move(c.id, RECENT)) })
  return out
}
