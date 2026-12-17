<!-- Copyright 2026 Citrix Systems, Inc. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

<script lang="ts">
import { ref } from 'vue'
import type { IconName } from './Icon.vue'

export interface MenuItem {
  label: string
  // Runs once the menu has closed and focus is back on its button, so an
  // action that moves focus on purpose (a dialog, a rename field) has the
  // last word. An item with children opens them instead.
  action?: () => void
  danger?: boolean
  // A line under the label saying what the item does.
  description?: string
  // Why the item can't be used now. The item stays in the menu, and stays
  // focusable, so the reason is heard as well as seen. Choosing it does nothing.
  unavailable?: string
  // Set on each of a set of choices: whether this one is chosen.
  checked?: boolean
  icon?: IconName
  // A class for the icon, for its colour.
  iconClass?: string
  // A colour square before the label, for a folder.
  swatch?: string
  // A submenu, one level deep: items, dividers and headings.
  children?: MenuEntry[]
}
// A row of colours to choose from, under a label.
export interface MenuSwatches {
  kind: 'swatches'
  label: string
  icon?: IconName
  options: { label: string; color: string; pressed: boolean; choose: () => void }[]
}
// A label over the items that follow.
export interface MenuHeading { kind: 'heading'; label: string }
// A line of information. The menu's description, so it's heard on opening.
export interface MenuNote { kind: 'note'; label: string; icon?: IconName; iconClass?: string }
export type MenuEntry = MenuItem | MenuSwatches | MenuHeading | MenuNote | 'divider'

export function isItem(e: MenuEntry): e is MenuItem {
  return typeof e === 'object' && !('kind' in e)
}

// One menu is open at a time: opening one closes the others.
const openMenu = ref(0)
let lastId = 0
</script>

<script setup lang="ts">
// A ⋯ button and the menu it opens: one control in place of a row of icon
// buttons. The menu is a menu to assistive technology and works from the
// keyboard: arrow keys, Home and End move through it, a letter jumps to the
// next item starting with it, → opens a submenu and ← closes it, Escape
// closes the menu and Tab moves on past its button. It's drawn at the top of
// the page, so a scrolling list or a clipped panel doesn't cut it off.
// openAt opens it at a point instead, for a right-click.
import { computed, nextTick, onBeforeUnmount, watch } from 'vue'
import { vTip } from '../directives/tip'
import Icon from './Icon.vue'

const props = withDefaults(defineProps<{
  items: MenuEntry[]
  // The button's name.
  label: string
  // The menu's name.
  menuLabel: string
  // A bordered button for a toolbar, or a small plain one for a list row.
  // chip shows triggerText rather than ⋯, for a menu of choices. icon shows
  // the trigger slot, for a header's icon button.
  variant?: 'toolbar' | 'row' | 'chip' | 'icon'
  triggerText?: string
  tip?: string
}>(), { variant: 'row', tip: undefined })

const id = ++lastId
const menuId = `action-menu-${id}`
const open = ref(false)
const trigger = ref<HTMLButtonElement | null>(null)
const menu = ref<HTMLElement | null>(null)
const subMenu = ref<HTMLElement | null>(null)
// Hidden until it's measured, so it doesn't flash at the corner of the page.
const place = ref<Record<string, string>>({})
const subPlace = ref<Record<string, string>>({})
// The open submenu: the index of its item.
const sub = ref<number | null>(null)
// Where openAt opened it, and what gets focus back when it closes.
let anchor: { x: number; y: number } | null = null
let returnTo: HTMLElement | null = null

const note = (item: MenuItem) => item.unavailable || item.description || ''
const subParent = computed(() => {
  const e = sub.value === null ? undefined : props.items[sub.value]
  return e && isItem(e) ? e : undefined
})
const subItems = computed<MenuEntry[]>(() => subParent.value?.children ?? [])
const noteIds = computed(() =>
  props.items.map((e, i) => (typeof e === 'object' && 'kind' in e && e.kind === 'note' ? `${menuId}-${i}` : '')).filter(Boolean).join(' ') || undefined,
)

function itemEls(root: HTMLElement | null = menu.value): HTMLElement[] {
  return Array.from(root?.querySelectorAll<HTMLElement>('[role^="menuitem"]') ?? [])
}
function focusAt(i: number, root: HTMLElement | null = menu.value) {
  itemEls(root)[i]?.focus()
}
const usable = (el: HTMLElement) => el.getAttribute('aria-disabled') !== 'true'

function fit(left: number, top: number, w: number, h: number) {
  const edge = 8
  const vw = window.innerWidth, vh = window.innerHeight
  return {
    left: `${Math.max(edge, Math.min(left, vw - w - edge))}px`,
    top: `${Math.max(edge, Math.min(top, vh - h - edge))}px`,
  }
}

// Below the button, right edges lined up; above it when there's no room
// below. At the pointer for openAt, flipped where it would leave the page.
function position() {
  const m = menu.value
  if (!m) return
  const w = m.offsetWidth, h = m.offsetHeight
  const vw = window.innerWidth, vh = window.innerHeight
  const edge = 8, gap = 4
  if (anchor) {
    const left = anchor.x + w > vw - edge ? anchor.x - w : anchor.x
    const top = anchor.y + h > vh - edge ? anchor.y - h : anchor.y
    place.value = fit(left, top, w, h)
    return
  }
  const t = trigger.value?.getBoundingClientRect()
  if (!t) return
  let left = t.right - w
  if (left < edge) left = Math.min(t.left, vw - w - edge)
  left = Math.max(edge, left)
  let top = t.bottom + gap
  if (top + h > vh - edge) top = t.top - gap - h >= edge ? t.top - gap - h : Math.max(edge, vh - edge - h)
  place.value = { left: `${left}px`, top: `${top}px` }
}

async function show(at: 'first' | 'last') {
  openMenu.value = id
  sub.value = null
  place.value = { left: '0px', top: '0px', visibility: 'hidden' }
  open.value = true
  listen(true)
  await nextTick()
  position()
  // Shown before it's focused: a hidden element can't take focus.
  await nextTick()
  const els = itemEls()
  if (at === 'last') { focusAt(els.length - 1); return }
  // The first item that can be used, though the others can still be reached.
  focusAt(Math.max(0, els.findIndex(usable)))
}

function openAt(x: number, y: number, from?: HTMLElement | null) {
  anchor = { x, y }
  returnTo = from ?? null
  void show('first')
}

function hide(returnFocus: boolean) {
  if (!open.value) return
  open.value = false
  sub.value = null
  listen(false)
  if (openMenu.value === id) openMenu.value = 0
  const back = returnTo?.isConnected ? returnTo : trigger.value
  anchor = null
  returnTo = null
  if (returnFocus) back?.focus()
}

function toggle() {
  anchor = null
  returnTo = null
  if (open.value) hide(true)
  else void show('first')
}

function itemIndexOf(el: Element | null): number {
  const i = Number((el as HTMLElement | null)?.dataset?.index)
  return Number.isInteger(i) ? i : -1
}

async function openSub(i: number, focus: boolean) {
  if (sub.value !== i) {
    sub.value = i
    subPlace.value = { left: '0px', top: '0px', visibility: 'hidden' }
    await nextTick()
    const item = menu.value?.querySelector<HTMLElement>(`[data-index="${i}"]`)?.getBoundingClientRect()
    const m = menu.value?.getBoundingClientRect()
    const s = subMenu.value
    if (!item || !m || !s) return
    const w = s.offsetWidth, h = s.offsetHeight
    const right = m.right - 2
    const left = right + w > window.innerWidth - 8 ? m.left - w + 2 : right
    subPlace.value = fit(left, item.top - 6, w, h)
    await nextTick()
  }
  if (focus) focusAt(Math.max(0, itemEls(subMenu.value).findIndex(usable)), subMenu.value)
}

function closeSub(focusParent: boolean) {
  const i = sub.value
  sub.value = null
  if (focusParent && i !== null) menu.value?.querySelector<HTMLElement>(`[data-index="${i}"]`)?.focus()
}

function choose(item: MenuItem, i?: number) {
  if (item.children) {
    if (i !== undefined) void openSub(i, true)
    return
  }
  if (item.unavailable) return
  hide(true)
  item.action?.()
}

function chooseSwatch(o: MenuSwatches['options'][number]) {
  hide(true)
  o.choose()
}

function onTriggerKey(e: KeyboardEvent) {
  if (e.key !== 'ArrowDown' && e.key !== 'ArrowUp') return
  e.preventDefault()
  anchor = null
  returnTo = null
  void show(e.key === 'ArrowDown' ? 'first' : 'last')
}

// Up, down, Home, End and a letter, in either menu.
function moveIn(e: KeyboardEvent, root: HTMLElement | null): boolean {
  const els = itemEls(root)
  const n = els.length
  const i = els.indexOf(document.activeElement as HTMLElement)
  switch (e.key) {
    case 'ArrowDown': e.preventDefault(); focusAt((i + 1) % n, root); return true
    case 'ArrowUp': e.preventDefault(); focusAt(i <= 0 ? n - 1 : i - 1, root); return true
    case 'Home': e.preventDefault(); focusAt(0, root); return true
    case 'End': e.preventDefault(); focusAt(n - 1, root); return true
  }
  if (e.key.length !== 1 || e.ctrlKey || e.metaKey || e.altKey || !e.key.trim()) return false
  const key = e.key.toLowerCase()
  for (let k = 1; k <= n; k++) {
    const j = (i + k) % n
    if (els[j].textContent?.trim().toLowerCase().startsWith(key)) { focusAt(j, root); return true }
  }
  return false
}

function onMenuKey(e: KeyboardEvent) {
  const el = document.activeElement as HTMLElement | null
  // Left and right move along a row of colours.
  if (el?.classList.contains('am-swatch') && (e.key === 'ArrowLeft' || e.key === 'ArrowRight')) {
    e.preventDefault()
    const row = Array.from(el.parentElement?.children ?? []) as HTMLElement[]
    const j = row.indexOf(el) + (e.key === 'ArrowRight' ? 1 : -1)
    row[(j + row.length) % row.length]?.focus()
    return
  }
  const i = itemIndexOf(el)
  const item = i >= 0 ? props.items[i] : undefined
  if (item && isItem(item) && item.children && (e.key === 'ArrowRight' || e.key === 'Enter' || e.key === ' ')) {
    e.preventDefault()
    void openSub(i, true)
    return
  }
  switch (e.key) {
    case 'Escape':
      // Only the menu closes, not the panel or dialog it's in.
      e.preventDefault(); e.stopPropagation(); hide(true); return
    case 'Tab':
      // Back to the button, and the browser's Tab goes on from there: to what
      // follows the button, or with Shift what's before it.
      hide(true); return
  }
  if (moveIn(e, menu.value)) closeSub(false)
}

function onSubKey(e: KeyboardEvent) {
  switch (e.key) {
    case 'ArrowLeft':
    case 'Escape':
      e.preventDefault(); e.stopPropagation(); closeSub(true); return
    case 'Tab':
      e.preventDefault(); hide(true); return
  }
  moveIn(e, subMenu.value)
}

function onItemHover(i: number, item: MenuItem) {
  if (item.children) void openSub(i, false)
  else if (sub.value !== null) closeSub(false)
}

// A press anywhere else closes it, and so does scrolling or resizing the
// page, which would leave it pointing at nothing. Focus stays where it went.
function onPointerDown(e: PointerEvent) {
  const t = e.target as Node
  if (menu.value?.contains(t) || subMenu.value?.contains(t) || trigger.value?.contains(t)) return
  hide(false)
}
function onScroll(e: Event) {
  const t = e.target as Node
  if (menu.value?.contains(t) || subMenu.value?.contains(t)) return
  hide(false)
}
function onResize() { hide(false) }
function listen(on: boolean) {
  if (on) {
    document.addEventListener('pointerdown', onPointerDown, true)
    window.addEventListener('scroll', onScroll, true)
    window.addEventListener('resize', onResize)
  } else {
    document.removeEventListener('pointerdown', onPointerDown, true)
    window.removeEventListener('scroll', onScroll, true)
    window.removeEventListener('resize', onResize)
  }
}

watch(openMenu, (v) => { if (v !== id) hide(false) })
onBeforeUnmount(() => hide(false))

defineExpose({ focus: () => trigger.value?.focus(), openAt, isOpen: () => open.value })
</script>

<template>
  <span class="am" :class="{ open }" @click.stop>
    <button
      ref="trigger"
      type="button"
      class="am-trigger"
      :class="variant"
      :aria-label="label"
      aria-haspopup="menu"
      :aria-expanded="open"
      :aria-controls="open ? menuId : undefined"
      v-tip="tip"
      @click="toggle"
      @keydown="onTriggerKey"
    >
      <slot v-if="variant === 'icon'" name="trigger" />
      <template v-else-if="triggerText">
        <span>{{ triggerText }}</span>
        <svg viewBox="0 0 16 16" width="10" height="10" fill="currentColor" aria-hidden="true"><path d="M4.22 6.22a.75.75 0 0 1 1.06 0L8 8.94l2.72-2.72a.75.75 0 1 1 1.06 1.06l-3.25 3.25a.75.75 0 0 1-1.06 0L4.22 7.28a.75.75 0 0 1 0-1.06z"/></svg>
      </template>
      <svg v-else viewBox="0 0 24 24" :width="variant === 'toolbar' ? 18 : 16" :height="variant === 'toolbar' ? 18 : 16" fill="currentColor" aria-hidden="true">
        <circle cx="5" cy="12" r="1.9" /><circle cx="12" cy="12" r="1.9" /><circle cx="19" cy="12" r="1.9" />
      </svg>
    </button>
    <Teleport to="body">
      <div
        v-if="open"
        :id="menuId"
        ref="menu"
        class="am-menu"
        role="menu"
        :aria-label="menuLabel"
        :aria-describedby="noteIds"
        :style="place"
        @keydown="onMenuKey"
      >
        <template v-for="(entry, i) in props.items" :key="i">
          <div v-if="entry === 'divider'" class="am-divider" role="separator"></div>
          <div v-else-if="'kind' in entry && entry.kind === 'heading'" class="am-heading" role="presentation">{{ entry.label }}</div>
          <div v-else-if="'kind' in entry && entry.kind === 'note'" :id="`${menuId}-${i}`" class="am-hint" role="presentation">
            <Icon v-if="entry.icon" :name="entry.icon" :size="14" :class="entry.iconClass" :filled="entry.icon === 'star'" />
            <span>{{ entry.label }}</span>
          </div>
          <div v-else-if="'kind' in entry && entry.kind === 'swatches'" class="am-swatches" role="group" :aria-labelledby="`${menuId}-${i}`">
            <div :id="`${menuId}-${i}`" class="am-swatch-head">
              <Icon v-if="entry.icon" :name="entry.icon" :size="16" class="am-icon" />
              <span class="am-label">{{ entry.label }}</span>
            </div>
            <div class="am-swatch-row">
              <button
                v-for="o in entry.options"
                :key="o.label"
                type="button"
                role="menuitemradio"
                tabindex="-1"
                class="am-swatch"
                :aria-checked="o.pressed"
                :aria-label="o.label"
                :style="{ '--sw': o.color }"
                v-tip="o.label"
                @click="chooseSwatch(o)"
              ><span></span></button>
            </div>
          </div>
          <button
            v-else-if="isItem(entry)"
            type="button"
            :role="entry.checked === undefined ? 'menuitem' : 'menuitemradio'"
            tabindex="-1"
            class="am-item"
            :class="{ danger: entry.danger, unavailable: !!entry.unavailable, choice: entry.checked !== undefined, parent: !!entry.children, 'is-open': sub === i }"
            :data-index="i"
            :aria-checked="entry.checked"
            :aria-disabled="entry.unavailable ? 'true' : undefined"
            :aria-haspopup="entry.children ? 'menu' : undefined"
            :aria-expanded="entry.children ? sub === i : undefined"
            :aria-labelledby="`${menuId}-${i}`"
            :aria-describedby="note(entry) ? `${menuId}-${i}-note` : undefined"
            @click="choose(entry, i)"
            @mouseenter="onItemHover(i, entry)"
          >
            <span class="am-line">
              <Icon v-if="entry.icon" :name="entry.icon" :size="16" :class="entry.iconClass || 'am-icon'" :filled="entry.icon === 'star'" />
              <span v-else-if="entry.swatch" class="am-dot" :style="{ background: entry.swatch }" aria-hidden="true"></span>
              <span :id="`${menuId}-${i}`" class="am-label">{{ entry.label }}</span>
              <Icon v-if="entry.children" name="chevronRight" :size="14" class="am-more" />
            </span>
            <span v-if="note(entry)" :id="`${menuId}-${i}-note`" class="am-note" :class="{ indented: entry.icon || entry.swatch }">{{ note(entry) }}</span>
            <svg v-if="entry.checked" class="am-check" viewBox="0 0 16 16" width="14" height="14" fill="currentColor" aria-hidden="true"><path d="M13.78 4.22a.75.75 0 0 1 0 1.06l-7.25 7.25a.75.75 0 0 1-1.06 0L2.22 9.28a.75.75 0 0 1 1.06-1.06L6 10.94l6.72-6.72a.75.75 0 0 1 1.06 0z"/></svg>
          </button>
        </template>
      </div>
      <div
        v-if="open && sub !== null"
        ref="subMenu"
        class="am-menu am-sub"
        role="menu"
        :aria-label="subParent?.label || menuLabel"
        :style="subPlace"
        @keydown="onSubKey"
      >
        <template v-for="(entry, j) in subItems" :key="j">
          <div v-if="entry === 'divider'" class="am-divider" role="separator"></div>
          <div v-else-if="'kind' in entry && entry.kind === 'heading'" class="am-heading" role="presentation">{{ entry.label }}</div>
          <button
            v-else-if="isItem(entry)"
            type="button"
            :role="entry.checked === undefined ? 'menuitem' : 'menuitemradio'"
            tabindex="-1"
            class="am-item"
            :class="{ danger: entry.danger, unavailable: !!entry.unavailable, choice: entry.checked !== undefined }"
            :aria-checked="entry.checked"
            :aria-disabled="entry.unavailable ? 'true' : undefined"
            :aria-describedby="note(entry) ? `${menuId}-s${j}-note` : undefined"
            @click="choose(entry)"
          >
            <span class="am-line">
              <Icon v-if="entry.icon" :name="entry.icon" :size="16" :class="entry.iconClass || 'am-icon'" :filled="entry.icon === 'star'" />
              <span v-else-if="entry.swatch" class="am-dot" :style="{ background: entry.swatch }" aria-hidden="true"></span>
              <span class="am-label">{{ entry.label }}</span>
            </span>
            <span v-if="note(entry)" :id="`${menuId}-s${j}-note`" class="am-note" :class="{ indented: entry.icon || entry.swatch }">{{ note(entry) }}</span>
            <svg v-if="entry.checked" class="am-check" viewBox="0 0 16 16" width="14" height="14" fill="currentColor" aria-hidden="true"><path d="M13.78 4.22a.75.75 0 0 1 0 1.06l-7.25 7.25a.75.75 0 0 1-1.06 0L2.22 9.28a.75.75 0 0 1 1.06-1.06L6 10.94l6.72-6.72a.75.75 0 0 1 1.06 0z"/></svg>
          </button>
        </template>
      </div>
    </Teleport>
  </span>
</template>

<style scoped>
.am { display: inline-flex; flex-shrink: 0; }
.am-trigger {
  display: inline-flex; align-items: center; justify-content: center;
  background: none; color: var(--text2); cursor: pointer; padding: 0;
  transition: background .12s, color .12s, border-color .12s;
}
.am-trigger svg { display: block; }
.am-trigger.toolbar {
  width: 34px; height: 34px; border: 1px solid var(--border); border-radius: 8px;
}
.am-trigger.toolbar:hover,
.am-trigger.toolbar[aria-expanded="true"] { color: var(--text); border-color: var(--text2); background: var(--surface2); }
.am-trigger.row {
  width: 24px; height: 24px; border: none; border-radius: 5px;
}
.am-trigger.row:hover,
.am-trigger.row[aria-expanded="true"] { color: var(--text); background: var(--surface3); }
.am-trigger.chip {
  gap: 4px; height: 26px; padding: 0 7px 0 9px; border: 1px solid var(--border); border-radius: 6px;
  font: inherit; font-size: 12px; font-weight: 600;
}
.am-trigger.chip:hover,
.am-trigger.chip[aria-expanded="true"] { color: var(--text); background: var(--surface2); }
.am-trigger.icon {
  width: 28px; height: 28px; border: none; border-radius: 6px;
}
.am-trigger.icon:hover,
.am-trigger.icon[aria-expanded="true"] { color: var(--text); background: var(--hover); }
@media (max-width: 768px) {
  .am-trigger.toolbar { width: 32px; height: 32px; }
}

.am-menu {
  position: fixed; z-index: 900;
  min-width: 190px; max-width: min(300px, calc(100vw - 16px));
  max-height: calc(100vh - 16px); overflow-y: auto;
  padding: 5px;
  background: var(--surface); border: 1px solid var(--border); border-radius: 10px;
  box-shadow: 0 12px 40px rgba(0,0,0,.28);
  animation: amPop .1s ease;
}
.am-sub { z-index: 901; }
@keyframes amPop { from { opacity: 0; transform: translateY(-3px); } to { opacity: 1; transform: none; } }
@media (prefers-reduced-motion: reduce) { .am-menu { animation: none; } }
.am-item {
  display: flex; flex-direction: column; align-items: flex-start; gap: 2px;
  width: 100%; padding: 7px 10px; border: none; border-radius: 7px;
  background: none; color: var(--text); font: inherit; font-size: 13px; text-align: left;
  cursor: pointer;
}
.am-item:hover,
.am-item:focus,
.am-item.is-open { background: var(--hover); }
.am-item:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
.am-line { display: flex; align-items: center; gap: 9px; width: 100%; min-width: 0; }
.am-label { font-weight: 500; min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.am-icon { color: var(--text2); }
.am-item.danger .am-icon { color: inherit; }
.am-more { margin-left: auto; color: var(--text2); }
.am-dot { width: 10px; height: 10px; border-radius: 3px; flex-shrink: 0; margin: 0 3px; }
.am-item.choice { position: relative; padding-right: 32px; }
.am-check { position: absolute; right: 10px; top: 9px; color: var(--accent); }
.am-note { font-size: 11.5px; line-height: 1.35; color: var(--text2); }
.am-note.indented { padding-left: 25px; }
.am-item:hover .am-note,
.am-item:focus .am-note { color: var(--text); }
.am-item.danger { color: var(--red); }
.am-item.danger:hover,
.am-item.danger:focus { background: color-mix(in srgb, var(--red) 12%, transparent); }
.am-item.unavailable { cursor: default; }
.am-item.unavailable .am-label { color: var(--text3); }
.am-divider { height: 1px; margin: 5px 4px; background: var(--border); }
.am-heading {
  padding: 8px 10px 4px; font-size: 11px; font-weight: 600; color: var(--text3);
  text-transform: uppercase; letter-spacing: .06em;
}
.am-hint {
  display: flex; align-items: center; gap: 9px; padding: 6px 10px 7px;
  font-size: 12px; color: var(--text2);
}
.am-swatch-head { display: flex; align-items: center; gap: 9px; padding: 7px 10px 2px; font-size: 13px; color: var(--text); }
.am-swatch-row { display: flex; gap: 2px; padding: 2px 6px 6px 31px; }
.am-swatch {
  width: 30px; height: 30px; display: inline-flex; align-items: center; justify-content: center;
  border: none; border-radius: 50%; background: none; cursor: pointer; padding: 0;
}
.am-swatch span { width: 18px; height: 18px; border-radius: 50%; background: var(--sw); }
.am-swatch[aria-checked="true"] span { box-shadow: 0 0 0 2px var(--surface), 0 0 0 4px var(--sw); }
.am-swatch:hover span { transform: scale(1.1); }
.am-swatch:focus-visible { outline: 2px solid var(--accent); outline-offset: -2px; }
</style>
