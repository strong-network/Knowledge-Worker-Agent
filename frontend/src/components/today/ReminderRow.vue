<!-- Copyright 2026 Citrix Systems, Inc. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

<script setup lang="ts">
// A reminder on Today: a round Done button, what and when, Snooze and ….
// Done, Snooze and Delete take effect at once, with Undo in a toast. Pick a
// date and time and Edit open a small dialog.
import { computed, nextTick, ref } from 'vue'
import type { Reminder } from '../../api'
import { useRemindersStore } from '../../stores/reminders'
import { useSessionsStore } from '../../stores/sessions'
import { useTabsStore } from '../../stores/tabs'
import ActionMenu, { type MenuEntry } from '../ActionMenu.vue'
import Icon from '../Icon.vue'
import { vTip } from '../../directives/tip'

const props = defineProps<{ reminder: Reminder; now: number; dayStart: number }>()
const reminders = useRemindersStore()
const sessions = useSessionsStore()
const tabs = useTabsStore()

const r = computed(() => props.reminder)
const at = computed(() => Date.parse(r.value.remind_at))

const dayEnd = computed(() => {
  const d = new Date(props.dayStart)
  d.setDate(d.getDate() + 1)
  return d.getTime()
})

function clock(ms: number): string {
  return new Date(ms).toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })
}
function dayAndTime(ms: number): string {
  return new Date(ms).toLocaleString(undefined, { weekday: 'short', day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })
}

// "Overdue since Fri", "Today 09:00", "Wed 25 Nov, 09:00".
const when = computed(() => {
  const t = at.value
  if (t < props.dayStart) {
    const week = props.dayStart - 6 * 86_400_000
    const day = t >= week
      ? new Date(t).toLocaleDateString(undefined, { weekday: 'short' })
      : new Date(t).toLocaleDateString(undefined, { day: 'numeric', month: 'short' })
    return { text: `Overdue since ${day}`, overdue: true }
  }
  if (t < dayEnd.value) return { text: `Today ${clock(t)}`, overdue: false }
  return { text: dayAndTime(t), overdue: false }
})
const now = computed(() => at.value <= props.now)

// When the thing itself is due, else the chat it came from.
const source = computed(() => {
  const due = r.value.due_at
  if (due) {
    const m = /^(\d{4})-(\d\d)-(\d\d)$/.exec(due)
    const d = m ? new Date(+m[1], +m[2] - 1, +m[3]) : new Date(due)
    if (!Number.isNaN(d.getTime())) {
      return m
        ? `due ${d.toLocaleDateString(undefined, { weekday: 'short', day: 'numeric', month: 'short' })}`
        : `due ${dayAndTime(d.getTime())}`
    }
  }
  const chat = r.value.session_id ? sessions.sessions.find(s => s.id === r.value.session_id) : undefined
  return chat ? `from ${chat.name || 'Untitled'}` : ''
})
const REPEATS: Record<Reminder['repeat'], string> = { none: '', daily: 'every day', weekdays: 'every weekday', weekly: 'every week' }

function at9(daysFromToday: number): Date {
  const d = new Date(props.dayStart)
  d.setDate(d.getDate() + daysFromToday)
  d.setHours(9, 0, 0, 0)
  return d
}

function snooze(until: Date) {
  void reminders.change(r.value, 'snooze', { remind_at: until.toISOString() }, `Snoozed until ${dayAndTime(until.getTime())}`)
}

const snoozeItems = computed<MenuEntry[]>(() => {
  const items: MenuEntry[] = []
  // Three hours on, at the next half hour, while that's still this evening.
  const later = new Date(props.now + 3 * 3_600_000)
  later.setMinutes(later.getMinutes() < 30 ? 30 : 60, 0, 0)
  const tenPm = new Date(props.dayStart)
  tenPm.setHours(22, 0, 0, 0)
  if (later <= tenPm) items.push({ label: 'Later today', description: clock(later.getTime()), action: () => snooze(later) })
  const tomorrow = at9(1)
  items.push({ label: 'Tomorrow', description: dayAndTime(tomorrow.getTime()), action: () => snooze(tomorrow) })
  // Next Monday.
  const monday = at9(((8 - new Date(props.dayStart).getDay()) % 7) || 7)
  items.push({ label: 'Next week', description: dayAndTime(monday.getTime()), action: () => snooze(monday) })
  items.push('divider', { label: 'Pick a date and time…', action: () => openDialog('pick') })
  return items
})

const moreItems = computed<MenuEntry[]>(() => {
  const items: MenuEntry[] = [{ label: 'Edit', icon: 'pencil', action: () => openDialog('edit') }]
  const sid = r.value.session_id
  if (sid && sessions.sessions.some(s => s.id === sid)) {
    items.push({ label: 'Open chat', icon: 'goto', action: () => tabs.openInNewTab(sid) })
  }
  items.push({ label: 'Delete', icon: 'trash', danger: true, action: () => void reminders.change(r.value, 'cancel', {}, 'Reminder deleted') })
  return items
})

function done() {
  void reminders.change(r.value, 'done', {}, next =>
    next.state === 'done' ? 'Reminder done' : `Done. Next time: ${dayAndTime(Date.parse(next.remind_at))}`)
}

// The dialogs: a date and time to snooze to, or the reminder to edit.
const dialog = ref<HTMLDialogElement | null>(null)
const mode = ref<'pick' | 'edit'>('pick')
const formTime = ref('')
const formText = ref('')
const formRepeat = ref<Reminder['repeat']>('none')
const formError = ref('')

// A time as the browser's date and time input wants it: local YYYY-MM-DDTHH:MM.
function localInput(ms: number): string {
  const d = new Date(ms)
  const p = (n: number) => String(n).padStart(2, '0')
  return `${d.getFullYear()}-${p(d.getMonth() + 1)}-${p(d.getDate())}T${p(d.getHours())}:${p(d.getMinutes())}`
}

async function openDialog(kind: 'pick' | 'edit') {
  mode.value = kind
  formError.value = ''
  formText.value = r.value.text
  formRepeat.value = r.value.repeat
  formTime.value = localInput(kind === 'pick' ? at9(1).getTime() : at.value)
  await nextTick()
  dialog.value?.showModal()
}

async function submit() {
  const t = new Date(formTime.value)
  if (Number.isNaN(t.getTime())) { formError.value = 'Choose a date and time.'; return }
  const changedTime = formTime.value !== localInput(at.value)
  if ((mode.value === 'pick' || changedTime) && t.getTime() <= Date.now()) {
    formError.value = 'Choose a time that is still to come.'
    return
  }
  if (mode.value === 'pick') {
    dialog.value?.close()
    snooze(t)
    return
  }
  const text = formText.value.trim()
  if (!text) { formError.value = 'Say what to remind you of.'; return }
  const detail: { text?: string; remind_at?: string; repeat?: string } = {}
  if (text !== r.value.text) detail.text = text
  if (changedTime) detail.remind_at = t.toISOString()
  if (formRepeat.value !== r.value.repeat) detail.repeat = formRepeat.value
  dialog.value?.close()
  if (Object.keys(detail).length) await reminders.change(r.value, 'edit', detail, 'Reminder changed')
}
</script>

<template>
  <li class="td-row td-reminder">
    <span class="td-lead">
      <button type="button" class="rr-done" :aria-label="`Done: ${r.text}`" v-tip="'Done'" @click="done">
        <Icon name="check" :size="12" />
      </button>
    </span>
    <div class="td-text">
      <div class="td-title">{{ r.text }}</div>
      <div class="td-details">
        <Icon name="bell" :size="13" /> Reminder
        · <strong v-if="now" :class="{ 'td-attention': when.overdue, 'rr-now': !when.overdue }">{{ when.text }}</strong><span v-else>{{ when.text }}</span>
        <template v-if="r.repeat !== 'none'"> · {{ REPEATS[r.repeat] }}</template>
        <template v-if="source"> · {{ source }}</template>
      </div>
    </div>
    <div class="td-actions">
      <ActionMenu variant="chip" trigger-text="Snooze" :label="`Snooze: ${r.text}`" menu-label="Snooze until" :items="snoozeItems" />
      <ActionMenu variant="row" :label="`More for: ${r.text}`" menu-label="Reminder" :items="moreItems" />
    </div>

    <dialog ref="dialog" class="rr-dialog" :aria-label="mode === 'pick' ? 'Snooze until' : 'Edit reminder'">
      <form method="dialog" @submit.prevent="submit">
        <h3>{{ mode === 'pick' ? 'Snooze until' : 'Edit reminder' }}</h3>
        <label v-if="mode === 'edit'">
          Remind me to
          <input v-model="formText" type="text" maxlength="300" required />
        </label>
        <label>
          {{ mode === 'pick' ? 'Date and time' : 'When' }}
          <input v-model="formTime" type="datetime-local" required />
        </label>
        <label v-if="mode === 'edit'">
          Repeat
          <select v-model="formRepeat">
            <option value="none">Doesn't repeat</option>
            <option value="daily">Every day</option>
            <option value="weekdays">Every weekday</option>
            <option value="weekly">Every week</option>
          </select>
        </label>
        <p v-if="formError" class="rr-error" role="alert">{{ formError }}</p>
        <div class="rr-buttons">
          <button type="button" class="rr-cancel" @click="dialog?.close()">Cancel</button>
          <button type="submit" class="rr-ok">{{ mode === 'pick' ? 'Snooze' : 'Save' }}</button>
        </div>
      </form>
    </dialog>
  </li>
</template>

<style scoped>
.rr-done {
  display: inline-flex; align-items: center; justify-content: center;
  width: 22px; height: 22px; padding: 0; border-radius: 50%;
  border: 1.5px solid var(--text3); background: none; color: transparent; cursor: pointer;
}
.rr-done:hover, .rr-done:focus-visible { border-color: var(--accent); color: var(--accent); }
.rr-done:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
.rr-now { font-weight: 600; color: var(--text); }

.rr-dialog {
  width: min(400px, calc(100vw - 32px)); padding: 20px; border: 1px solid var(--border); border-radius: 12px;
  background: var(--surface); color: var(--text); box-shadow: 0 12px 40px rgba(0, 0, 0, .3);
}
.rr-dialog::backdrop { background: rgba(0, 0, 0, .45); }
.rr-dialog h3 { margin: 0 0 14px; font-size: 16px; }
.rr-dialog label { display: flex; flex-direction: column; gap: 6px; margin-bottom: 12px; font-size: 13px; color: var(--text2); }
.rr-dialog input, .rr-dialog select {
  padding: 8px 10px; border: 1px solid var(--border); border-radius: 8px;
  background: var(--surface2); color: var(--text); font: inherit; font-size: 14px;
}
.rr-dialog input:focus, .rr-dialog select:focus { outline: 2px solid var(--accent); outline-offset: -1px; }
.rr-error { margin: 0 0 10px; color: var(--red); font-size: 13px; }
.rr-buttons { display: flex; justify-content: flex-end; gap: 8px; }
.rr-buttons button {
  padding: 7px 14px; border-radius: 8px; font: inherit; font-size: 14px; cursor: pointer;
}
.rr-cancel { border: 1px solid var(--border); background: var(--surface); color: var(--text); }
.rr-ok { border: 1px solid var(--accent); background: var(--accent); color: #fff; }
</style>
