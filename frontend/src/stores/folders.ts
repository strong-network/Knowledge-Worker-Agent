// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

// The chat list's folders. A chat is in Starred (its favorite flag), one folder
// of the user's own, or Recent; temporary chats have a group of their own until
// they're kept. The folders are kept on the server; how the list is sorted and
// which folders are collapsed are this browser's.

import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import * as api from '../api'
import type { ChatFolder, FolderColor, Session } from '../api'
import { useSessionsStore } from './sessions'
import { useUiStore } from './ui'

export type SortMode = 'activity' | 'name'
export type GroupKind = 'starred' | 'folder' | 'temporary' | 'recent'

export interface ChatNode {
  session: Session
  // Side chats, listed under the chat they came from.
  sides: Session[]
}

export interface ChatGroup {
  // 'starred', 'temporary', 'recent' or the folder's ID.
  id: string
  kind: GroupKind
  name: string
  color?: FolderColor
  chats: ChatNode[]
}

export const STARRED = 'starred'
export const RECENT = 'recent'
export const TEMPORARY = 'temporary'
export const MAX_FOLDER_NAME = 40
// How many chats Recent shows before "Show all".
export const RECENT_SHORT = 5

export const COLOR_NAMES: Record<FolderColor, string> = {
  teal: 'Teal', purple: 'Purple', magenta: 'Magenta', brown: 'Brown', slate: 'Slate', grey: 'Grey',
}
export const colorVar = (c?: FolderColor) => `var(--folder-${c || 'grey'})`

const PREFS_KEY = 'chatListPrefs'
interface Prefs { sort: SortMode; collapsed: string[]; recentAll: boolean }

function readPrefs(): Prefs {
  const fallback: Prefs = { sort: 'activity', collapsed: [], recentAll: false }
  try {
    const raw = localStorage.getItem(PREFS_KEY)
    if (raw) {
      const p = JSON.parse(raw)
      return {
        sort: p.sort === 'name' ? 'name' : 'activity',
        collapsed: Array.isArray(p.collapsed) ? p.collapsed.filter((x: unknown) => typeof x === 'string') : [],
        recentAll: p.recentAll === true,
      }
    }
    // The list before folders remembered Starred, Recent and Temporary closed.
    const was = (key: string) => localStorage.getItem(key) === '0'
    fallback.collapsed = [
      ...(was('starredOpen') ? [STARRED] : []),
      ...(was('recentOpen') ? [RECENT] : []),
      ...(was('temporaryOpen') ? [TEMPORARY] : []),
    ]
  } catch { /* private mode: nothing is remembered */ }
  return fallback
}

const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' })
export const byName = (a: string, b: string) => collator.compare(a, b)

/** When a chat was last active, in ms. */
export function activityOf(s: Session): number {
  const t = Date.parse(s.activity_at || s.updated_at || s.created_at || '')
  return Number.isNaN(t) ? 0 : t
}

/** What's wrong with a folder name, or '' if nothing. The server checks the same. */
export function folderNameProblem(raw: string, folders: ChatFolder[], except = ''): string {
  const name = raw.trim()
  if (!name) return 'Enter a folder name.'
  if ([...name].length > MAX_FOLDER_NAME) return `Use ${MAX_FOLDER_NAME} characters or fewer.`
  for (const r of ['Starred', 'Recent', 'Temporary']) {
    if (name.toLowerCase() === r.toLowerCase()) return `${r} is already a group in the chat list. Choose another name.`
  }
  if (folders.some(f => f.id !== except && f.name.toLowerCase() === name.toLowerCase())) {
    return 'A folder with this name already exists.'
  }
  return ''
}

function toast(msg: string, ms = 5000) {
  ;(window as any).showToast?.(msg, ms)
}
const quoted = (s?: Session) => `"${s?.name || 'Untitled'}"`

export const useFoldersStore = defineStore('folders', () => {
  const folders = ref<ChatFolder[]>([])
  const prefs = ref<Prefs>(readPrefs())

  function savePrefs() {
    try { localStorage.setItem(PREFS_KEY, JSON.stringify(prefs.value)) } catch { /* not remembered */ }
  }

  async function load() {
    try {
      folders.value = await api.fetchFolders()
    } catch (e) {
      console.error('Failed to load folders:', e)
    }
  }

  const sortMode = computed(() => prefs.value.sort)
  function setSort(mode: SortMode) {
    prefs.value.sort = mode
    savePrefs()
  }
  const isCollapsed = (id: string) => prefs.value.collapsed.includes(id)
  function toggleCollapsed(id: string) {
    const c = prefs.value.collapsed
    prefs.value.collapsed = c.includes(id) ? c.filter(x => x !== id) : [...c, id]
    savePrefs()
  }
  const recentAll = computed(() => prefs.value.recentAll)
  function setRecentAll(on: boolean) {
    prefs.value.recentAll = on
    savePrefs()
  }

  const folderById = computed(() => new Map(folders.value.map(f => [f.id, f])))
  const foldersByName = computed(() => [...folders.value].sort((a, b) => byName(a.name, b.name)))

  /** Where a chat is: 'starred', 'temporary', 'recent' or a folder's ID. */
  function placeOf(s: Session): string {
    if (s.temporary) return TEMPORARY
    if (s.favorite || s.pinned) return STARRED
    if (s.folder_id && folderById.value.has(s.folder_id)) return s.folder_id
    return RECENT
  }

  const tree = computed(() => {
    const sessions = useSessionsStore().sessions
    // A side chat is listed under its parent, in whichever group that is.
    // One level only: a side chat whose parent isn't listed, or is a side
    // chat itself, is listed like any other chat. Scheduled tasks' chats are
    // in Scheduled tasks.
    const byId = new Map(sessions.map(s => [s.id, s]))
    const listed = (s?: Session) => !!s && !s.task_id
    const sides = new Map<string, Session[]>()
    for (const s of sessions) {
      const p = s.parent_id ? byId.get(s.parent_id) : undefined
      if (listed(s) && listed(p) && !p!.parent_id) sides.set(p!.id, [...(sides.get(p!.id) ?? []), s])
    }
    const nested = new Set([...sides.values()].flat().map(s => s.id))
    const newest = (a: Session, b: Session) => activityOf(b) - activityOf(a)
    const named = (a: Session, b: Session) => byName(a.name || 'Untitled', b.name || 'Untitled') || newest(a, b)
    const node = (s: Session): ChatNode => ({ session: s, sides: (sides.get(s.id) ?? []).sort(newest) })

    const members = new Map<string, Session[]>()
    for (const s of sessions) {
      if (!listed(s) || nested.has(s.id)) continue
      const at = placeOf(s)
      members.set(at, [...(members.get(at) ?? []), s])
    }
    const chatsIn = (id: string, order: (a: Session, b: Session) => number) =>
      (members.get(id) ?? []).sort(order).map(node)
    const order = prefs.value.sort === 'name' ? named : newest

    const own: ChatGroup[] = folders.value.map(f => ({
      id: f.id, kind: 'folder' as const, name: f.name, color: f.color, chats: chatsIn(f.id, order),
    }))
    const latest = (g: ChatGroup) => Math.max(0, ...g.chats.map(c => activityOf(c.session)))
    const created = (g: ChatGroup) => Date.parse(folderById.value.get(g.id)?.created_at || '') || 0
    own.sort(prefs.value.sort === 'name'
      ? (a, b) => byName(a.name, b.name)
      : (a, b) => {
        if (!a.chats.length || !b.chats.length) return (a.chats.length ? -1 : b.chats.length ? 1 : created(a) - created(b))
        return latest(b) - latest(a)
      })

    return {
      starred: { id: STARRED, kind: 'starred', name: 'Starred', chats: chatsIn(STARRED, order) } as ChatGroup,
      folders: own,
      temporary: { id: TEMPORARY, kind: 'temporary', name: 'Temporary', chats: chatsIn(TEMPORARY, newest) } as ChatGroup,
      recent: { id: RECENT, kind: 'recent', name: 'Recent', chats: chatsIn(RECENT, newest) } as ChatGroup,
      nested,
    }
  })

  // ── Moving chats ──
  // Applied at once and undone, with a toast, if the server refuses.
  async function move(id: string, target: string) {
    const s = useSessionsStore().sessions.find(x => x.id === id)
    if (!s) return
    const before = { favorite: s.favorite, pinned: s.pinned, folder_id: s.folder_id }
    s.favorite = target === STARRED
    s.pinned = false
    s.folder_id = target === STARRED || target === RECENT ? '' : target
    try {
      await api.moveChat(id, target === RECENT ? '' : target)
      const where = target === STARRED ? 'Starred' : target === RECENT ? 'Recent' : folderById.value.get(target)?.name
      toast(`Moved ${quoted(s)} to ${where}.`, 3500)
    } catch (e) {
      Object.assign(s, before)
      if (e instanceof api.SessionError && e.status === 404) await Promise.all([load(), useSessionsStore().loadSessions()])
      toast(e instanceof api.SessionError && e.status < 500 ? e.message : `Couldn't move ${quoted(s)}. Try again.`)
    }
  }

  // ── Folders ──
  // "New folder…" from a chat's menu: the chat list opens its name field and
  // moves the chat into the folder made. The sidebar is shown for it.
  const newFolderRequest = ref<{ chatId?: string } | null>(null)
  function requestNewFolder(chatId?: string) {
    const ui = useUiStore()
    if (ui.sidebarCollapsed) ui.setSidebarCollapsed(false)
    if (window.matchMedia('(max-width: 768px)').matches && !ui.sidebarOpen) ui.toggleSidebar()
    newFolderRequest.value = { chatId }
  }

  function nextColor(): FolderColor {
    const used = new Set(folders.value.map(f => f.color))
    return api.FOLDER_COLORS.find(c => !used.has(c)) ?? api.FOLDER_COLORS[0]
  }

  /** Creates a folder; throws the server's reason if it refuses, for the name field. */
  async function create(name: string): Promise<ChatFolder> {
    const f = await api.createFolder(name.trim(), nextColor())
    folders.value = [...folders.value, f]
    // A new folder starts open, even if an old one with its ID was closed.
    if (isCollapsed(f.id)) toggleCollapsed(f.id)
    return f
  }

  /** Renames a folder; throws the server's reason if it refuses, for the name field. */
  async function rename(id: string, name: string) {
    const f = await api.updateFolder(id, { name: name.trim() })
    folders.value = folders.value.map(x => (x.id === id ? { ...x, name: f.name } : x))
  }

  async function recolor(id: string, color: FolderColor) {
    const f = folderById.value.get(id)
    if (!f || f.color === color) return
    const was = f.color
    folders.value = folders.value.map(x => (x.id === id ? { ...x, color } : x))
    try {
      await api.updateFolder(id, { color })
    } catch {
      folders.value = folders.value.map(x => (x.id === id ? { ...x, color: was } : x))
      toast(`Couldn't change the color of "${f.name}". Try again.`)
    }
  }

  /** Deletes a folder. Its chats move to Recent; none is deleted. */
  async function remove(id: string) {
    const f = folderById.value.get(id)
    if (!f) return
    const sessions = useSessionsStore().sessions
    const inside = sessions.filter(s => s.folder_id === id)
    const at = folders.value.indexOf(f)
    folders.value = folders.value.filter(x => x.id !== id)
    inside.forEach(s => { s.folder_id = '' })
    try {
      const { moved } = await api.deleteFolder(id)
      toast(moved
        ? `Deleted the folder "${f.name}". Its ${moved === 1 ? 'chat is' : `${moved} chats are`} in Recent.`
        : `Deleted the folder "${f.name}".`)
    } catch {
      const list = [...folders.value]
      list.splice(at, 0, f)
      folders.value = list
      inside.forEach(s => { s.folder_id = id })
      toast(`Couldn't delete the folder "${f.name}". Try again.`)
    }
  }

  return {
    folders, foldersByName, folderById, load, tree, placeOf,
    sortMode, setSort, isCollapsed, toggleCollapsed, recentAll, setRecentAll,
    move, create, rename, recolor, remove, nextColor, newFolderRequest, requestNewFolder,
  }
})
