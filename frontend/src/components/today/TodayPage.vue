<!-- Copyright 2026 Citrix Systems, Inc. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

<script setup lang="ts">
// The Today page, the first tab: what needs the user first, then today's
// scheduled runs. Needs you lists due reminders, chats waiting for an answer
// and missed scheduled runs (Do now), then results not seen yet (Ready to
// review), then reminders in the next 7 days (Coming up). "Start a new chat…"
// opens a new tab and sends the message there; an example fills one in.
import { computed, nextTick, ref } from 'vue'
import { useSessionsStore } from '../../stores/sessions'
import { useTabsStore } from '../../stores/tabs'
import { useUiStore } from '../../stores/ui'
import { useScheduledTasksStore } from '../../stores/scheduledTasks'
import { useTodayStore, type NeedItem, type ScheduledItem } from '../../stores/today'
import { useRemindersStore } from '../../stores/reminders'
import { useMemoryStore } from '../../stores/memory'
import { KIND_LABELS, noteDay, noteSource, proposalText } from '../../utils/memoryNotes'
import ReminderRow from './ReminderRow.vue'
import SwitchToggle from '../SwitchToggle.vue'
import { useMe } from '../../composables/useMe'
import Icon from '../Icon.vue'
import StatusMarker from '../StatusMarker.vue'

const sessions = useSessionsStore()
const tabs = useTabsStore()
const ui = useUiStore()
const tasks = useScheduledTasksStore()
const today = useTodayStore()
const reminders = useRemindersStore()
const OUTLOOK_CHOICES = [
  { value: 'always', label: 'Always' },
  { value: 'ask', label: 'Ask each time' },
  { value: 'never', label: 'Never' },
] as const
// Before the first answer the chat asks, as with Ask each time.
const outlookSetting = computed(() => reminders.outlook.setting || 'ask')
const memory = useMemoryStore()
const { firstName } = useMe()

// Until the first reminder: examples that fill in a new chat, which the user
// sends, each while the agent has its tools.
const examples = computed(() => {
  const out: { text: string; icon: 'bell' | 'memory' }[] = []
  if (reminders.tools) {
    out.push({ text: 'Remind me on Friday at 9:00 to send the weekly report', icon: 'bell' })
    out.push({ text: 'Remind me tomorrow to review the migration log', icon: 'bell' })
  }
  if (memory.available && memory.on && memory.tools) out.push({ text: 'Remember that I prefer short answers', icon: 'memory' })
  return out
})
const showExamples = computed(() => reminders.loaded && !reminders.used && examples.value.length > 0)

// The memory card: the introduction until the first note or while memory is
// off, then the 3 newest notes of the last 7 days.
const memoryIntro = computed(() => !memory.on || !memory.notes.length)
const remembered = computed(() => memory.recent.slice(0, 3))
const chatName = (id: string) => sessions.sessions.find(s => s.id === id)?.name

async function tryExample(text: string) {
  if (!(await tabs.newTab())) return
  const sid = sessions.currentSessionId
  if (!sid) return
  sessions.setDraft(sid, text)
  await nextTick()
  const input = document.querySelector('#prompt-input') as HTMLTextAreaElement | null
  input?.focus()
  input?.setSelectionRange(text.length, text.length)
}

// Ready to review can grow long after a few days away.
const REVIEW_SHOWN = 8
const showAllReview = ref(false)
const reviewShown = computed(() => (showAllReview.value ? today.review : today.review.slice(0, REVIEW_SHOWN)))

const dateLine = computed(() =>
  new Date(today.now).toLocaleDateString(undefined, { weekday: 'long', day: 'numeric', month: 'long' }),
)
const greeting = computed(() => {
  const h = new Date(today.now).getHours()
  const part = h >= 5 && h < 12 ? 'morning' : h >= 12 && h < 18 ? 'afternoon' : 'evening'
  return firstName.value ? `Good ${part}, ${firstName.value}` : `Good ${part}`
})

const plural = (n: number, one: string, many: string) => `${n} ${n === 1 ? one : many}`
const summary = computed(() => {
  if (!today.loaded) return ''
  const parts: string[] = []
  const now = today.doNow.length
  const fresh = today.review.length
  const runs = today.scheduled.length
  if (now) parts.push(plural(now, 'thing needs you now', 'things need you now'))
  if (fresh) parts.push(plural(fresh, 'new result', 'new results'))
  if (!parts.length) parts.push('Nothing needs you yet')
  if (runs) parts.push(plural(runs, 'scheduled run today', 'scheduled runs today'))
  return parts.length === 1 ? `${parts[0]}.` : parts.join(' · ')
})

function clock(ms: number): string {
  return new Date(ms).toLocaleTimeString(undefined, { hour: '2-digit', minute: '2-digit' })
}

function dayAndTime(ms: number): string {
  return new Date(ms).toLocaleString(undefined, { weekday: 'short', day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' })
}

// A past time, from now: "just now", "40 min ago", "3 h ago", else the day.
function ago(ms: number): string {
  if (!Number.isFinite(ms)) return ''
  const min = Math.floor((today.now - ms) / 60000)
  if (min < 1) return 'just now'
  if (min < 60) return `${min} min ago`
  if (ms >= today.dayStart) return `${Math.floor(min / 60)} h ago`
  return dayAndTime(ms)
}

// A time still to come, from now: "In 2 h 20 min".
function until(ms: number): string {
  const min = Math.ceil((ms - today.now) / 60000)
  if (min <= 0) return 'Due now'
  if (min < 60) return `In ${min} min`
  const h = Math.floor(min / 60)
  const m = min % 60
  return m ? `In ${h} h ${m} min` : `In ${h} h`
}

// When a missed run was due: the time today, else the day too.
function due(ms: number): string {
  if (!Number.isFinite(ms)) return ''
  return ms >= today.dayStart ? `was due at ${clock(ms)}` : `was due ${dayAndTime(ms)}`
}

function waitWhat(item: Extract<NeedItem, { kind: 'chat' }>): { when: string; detail: string; action: string } {
  if (item.wait?.signIn) return { when: 'Waiting for you to sign in', detail: '', action: 'Open' }
  return { when: 'Waiting for your answer', detail: item.wait?.question || '', action: 'Answer' }
}

const STATE_TEXT: Record<ScheduledItem['state'], string> = {
  upcoming: '', running: 'Running', succeeded: 'Done', failed: 'Failed',
}

function openChat(id: string) {
  tabs.openInNewTab(id)
}

function viewRun(item: ScheduledItem) {
  if (!item.sessionId) return
  if (item.runId) void tasks.markRunOpened(item.runId, item.taskId)
  openChat(item.sessionId)
}

const busy = ref(new Set<string>())
async function decide(id: string, title: string, action: 'run' | 'skip') {
  if (busy.value.has(id)) return
  busy.value = new Set(busy.value).add(id)
  try {
    await tasks.resolvePending(id, action)
    today.refreshSoon()
  } catch {
    ;(window as any).showToast?.(action === 'run' ? `Couldn't run ${title}. Try again.` : `Couldn't skip ${title}. Try again.`)
  } finally {
    const next = new Set(busy.value)
    next.delete(id)
    busy.value = next
  }
}

// Start a new chat…: Enter sends, Shift+Enter starts a new line.
const draft = ref('')
const box = ref<HTMLTextAreaElement | null>(null)
const starting = ref(false)

function resize() {
  const el = box.value
  if (!el) return
  el.style.height = 'auto'
  el.style.height = `${Math.min(el.scrollHeight, 160)}px`
}

async function startChat() {
  const text = draft.value.trim()
  if (!text || starting.value) return
  starting.value = true
  try {
    if (!(await tabs.newTab())) return
    const sid = sessions.currentSessionId
    if (!sid) return
    draft.value = ''
    void nextTick(resize)
    sessions.setDraft(sid, text)
    ui.sendOnOpen = sid
  } finally {
    starting.value = false
  }
}

function onKey(e: KeyboardEvent) {
  if (e.key === 'Enter' && !e.shiftKey && !e.isComposing) {
    e.preventDefault()
    void startChat()
  }
}
</script>

<template>
  <div id="today-view">
    <header class="td-head">
      <button
        class="hamburger-btn"
        :aria-label="ui.sidebarOpen ? 'Close menu' : 'Open menu'"
        title="Menu"
        @click="ui.toggleSidebar()"
      >
        <span></span><span></span><span></span>
      </button>
      <div class="td-hello">
        <p class="td-date">{{ dateLine }}</p>
        <h1>{{ greeting }}</h1>
        <p class="td-summary">{{ summary }}</p>
      </div>
      <form class="td-new" @submit.prevent="startChat">
        <textarea
          ref="box"
          v-model="draft"
          rows="1"
          placeholder="Start a new chat…"
          aria-label="Start a new chat"
          @input="resize"
          @keydown="onKey"
        />
        <button type="submit" class="td-send" aria-label="Send" :disabled="!draft.trim() || starting">
          <Icon name="arrowUp" :size="16" />
        </button>
      </form>
    </header>

    <div class="td-cols">
      <section class="td-card td-needs" aria-labelledby="td-needs-title">
        <h2 id="td-needs-title" class="td-card-title">Needs you <span class="td-sub">most urgent first</span></h2>
        <template v-if="!today.loaded" />
        <template v-else-if="today.doNow.length || today.review.length || today.comingUp.length">
          <template v-if="today.doNow.length">
            <h3 class="td-group td-attention">Do now</h3>
            <ul class="td-rows">
              <template v-for="item in today.doNow" :key="`${item.kind}-${item.id}`">
              <ReminderRow v-if="item.kind === 'reminder'" :reminder="item.reminder" :now="today.now" :day-start="today.dayStart" />
              <li v-else class="td-row">
                <template v-if="item.kind === 'chat'">
                  <span class="td-lead"><StatusMarker state="waiting" /></span>
                  <div class="td-text">
                    <div class="td-title">{{ item.title }}</div>
                    <div class="td-details">
                      <Icon name="chat" :size="13" /> Chat
                      · <strong class="td-attention">{{ waitWhat(item).when }}</strong>
                      <template v-if="waitWhat(item).detail"> · {{ waitWhat(item).detail }}</template>
                    </div>
                  </div>
                  <button type="button" class="td-btn" :aria-label="`${waitWhat(item).action} ${item.title}`" @click="openChat(item.id)">
                    {{ waitWhat(item).action }}
                  </button>
                </template>
                <template v-else>
                  <span class="td-lead"><Icon name="clock" :size="16" class="td-attention" /></span>
                  <div class="td-text">
                    <div class="td-title">{{ item.title }}</div>
                    <div class="td-details">
                      Scheduled task · <strong class="td-attention">Missed run</strong>
                      <template v-if="due(item.since)"> · {{ due(item.since) }}</template>
                    </div>
                  </div>
                  <div class="td-actions">
                    <button
                      type="button"
                      class="td-btn"
                      :disabled="busy.has(item.id)"
                      :aria-label="`Run now: ${item.title}`"
                      @click="decide(item.id, item.title, 'run')"
                    >Run now</button>
                    <button
                      type="button"
                      class="td-btn td-quiet"
                      :disabled="busy.has(item.id)"
                      :aria-label="`Skip: ${item.title}`"
                      @click="decide(item.id, item.title, 'skip')"
                    >Skip</button>
                  </div>
                </template>
              </li>
              </template>
            </ul>
          </template>
          <template v-if="today.review.length">
            <h3 class="td-group">Ready to review</h3>
            <ul class="td-rows">
              <li v-for="item in reviewShown" :key="item.id" class="td-row">
                <span class="td-lead"><StatusMarker state="new" /></span>
                <div class="td-text">
                  <div class="td-title">{{ item.title }}</div>
                  <div class="td-details">
                    <Icon name="chat" :size="13" /> Chat · <span class="td-info">New result</span>
                    <template v-if="ago(item.at)"> · finished {{ ago(item.at) }}</template>
                  </div>
                </div>
                <button type="button" class="td-btn" :aria-label="`Open ${item.title}`" @click="openChat(item.id)">Open</button>
              </li>
            </ul>
            <button
              v-if="today.review.length > REVIEW_SHOWN"
              type="button"
              class="td-more"
              @click="showAllReview = !showAllReview"
            >
              {{ showAllReview ? 'Show fewer' : `Show ${today.review.length - REVIEW_SHOWN} more` }}
            </button>
          </template>
          <template v-if="today.comingUp.length">
            <h3 class="td-group">Coming up</h3>
            <ul class="td-rows">
              <ReminderRow v-for="r in today.comingUp" :key="r.id" :reminder="r" :now="today.now" :day-start="today.dayStart" />
            </ul>
          </template>
        </template>
        <div v-else class="td-empty">
          <span class="td-check"><Icon name="check" :size="20" /></span>
          <p class="td-empty-title">You're all caught up</p>
          <p class="td-empty-text">Reminders you ask for, and chats that wait for your answer, show up here.</p>
          <div v-if="showExamples" class="td-try">
            <p class="td-try-title">Try asking</p>
            <button v-for="ex in examples" :key="ex.text" type="button" class="td-chip" @click="tryExample(ex.text)">
              <Icon :name="ex.icon" :size="14" /> {{ ex.text }}
            </button>
          </div>
        </div>
      </section>

      <div class="td-side">
      <section class="td-card td-sched" aria-labelledby="td-sched-title">
        <h2 id="td-sched-title" class="td-card-title">
          Scheduled today <span v-if="today.scheduled.length" class="td-count">{{ today.scheduled.length }}</span>
        </h2>
        <template v-if="!today.loaded" />
        <ul v-else-if="today.scheduled.length" class="td-rows">
          <li v-for="item in today.scheduled" :key="item.key" class="td-row td-run">
            <span class="td-time">{{ clock(item.at) }}</span>
            <div class="td-text">
              <div class="td-title">{{ item.name }}</div>
              <div class="td-details">
                <span v-if="item.state === 'upcoming'">{{ until(item.at) }}</span>
                <span v-else :class="`td-state-${item.state}`">{{ STATE_TEXT[item.state] }}</span>
              </div>
            </div>
            <button
              v-if="item.sessionId"
              type="button"
              class="td-link"
              :aria-label="`View ${item.name}`"
              @click="viewRun(item)"
            >View</button>
          </li>
        </ul>
        <div v-else class="td-sched-empty">
          <p>No scheduled runs today.</p>
          <button type="button" class="td-link" @click="ui.openScheduledTaskEditor(null)">Create a scheduled task</button>
        </div>
      </section>

      <section v-if="memory.loaded && memory.available" class="td-card td-memory" aria-labelledby="td-memory-title">
        <template v-if="memoryIntro">
          <h2 id="td-memory-title" class="td-card-title">KWA remembers what matters</h2>
          <div class="td-mem-body">
            <p>
              As you work, KWA keeps short notes about your preferences, your work and the decisions you make, so you
              don't have to repeat them.
            </p>
            <p>
              Notes come only from your chats, never from your mail, Teams messages or files. New notes appear on this
              page, and you can change or delete any of them.
            </p>
            <p v-if="!memory.on" class="td-mem-off">KWA isn't using or adding to its memory.</p>
            <p v-else-if="memory.learn.state === 'running'" class="td-mem-learn">
              Learning from your past chats: chat {{ memory.learn.read || 0 }} of {{ memory.learn.chats }}…
            </p>
            <div v-else-if="memory.learn.offered" class="td-mem-learn">
              <span>KWA can also learn from what you wrote in the last {{ memory.learn.days }} days.</span>
              <button type="button" class="td-btn" @click="memory.startLearning()">Learn from my chats</button>
            </div>
            <div class="td-mem-switch">
              <span>Let KWA remember things</span>
              <SwitchToggle :model-value="memory.on" label="Let KWA remember things" @update:model-value="memory.setOn($event)" />
            </div>
            <button type="button" class="td-link" @click="ui.openModal('memory')">Manage memory</button>
          </div>
        </template>
        <template v-else>
          <div class="td-mem-head">
            <h2 id="td-memory-title" class="td-card-title">Remembered lately</h2>
            <button type="button" class="td-btn" @click="ui.openModal('memory')">Review</button>
          </div>
          <ul v-if="remembered.length" class="td-rows">
            <li v-for="n in remembered" :key="n.id" class="td-row td-note">
              <div class="td-text">
                <div class="td-note-text">{{ n.text }}</div>
                <div class="td-note-meta">
                  <span class="td-kind" :class="n.kind">{{ KIND_LABELS[n.kind] }}</span>
                  <span v-if="n.internal" class="td-kind td-internal">Internal</span>
                  <template v-if="n.state === 'proposed'">{{ proposalText(n, memory.byId(n.replaces)) }}</template>
                  <template v-else>{{ noteSource(n, chatName) }}</template> · {{ noteDay(n, today.now) }}
                </div>
              </div>
              <template v-if="n.state === 'proposed'">
                <button type="button" class="td-link td-forget td-accept" :aria-label="`Accept: ${n.text}`" @click="memory.accept(n)">Accept</button>
                <button type="button" class="td-link td-forget" :aria-label="`Dismiss: ${n.text}`" @click="memory.dismiss(n)">Dismiss</button>
              </template>
              <button v-else type="button" class="td-link td-forget" :aria-label="`Forget: ${n.text}`" @click="memory.remove(n)">Forget</button>
            </li>
          </ul>
          <p v-else class="td-mem-empty">Nothing new remembered this week.</p>
        </template>
      </section>

      <section v-if="reminders.used && reminders.outlook.available" class="td-card td-outlook" aria-labelledby="td-outlook-title">
        <h2 id="td-outlook-title" class="td-card-title"><Icon name="calendar" :size="16" /> Add reminders to Outlook</h2>
        <div class="td-seg" role="group" aria-labelledby="td-outlook-title">
          <button
            v-for="o in OUTLOOK_CHOICES"
            :key="o.value"
            type="button"
            class="td-seg-btn"
            :aria-pressed="outlookSetting === o.value"
            @click="reminders.setOutlook(o.value)"
          >{{ o.label }}</button>
        </div>
        <p class="td-outlook-note">KWA adds an event at the reminder time and removes it when you finish the reminder early.</p>
      </section>
      </div>
    </div>
  </div>
</template>

<style scoped>
#today-view {
  flex: 1; min-height: 0; overflow-y: auto;
  background: var(--bg); color: var(--text);
  padding: 32px 40px 40px;
}
.td-head {
  display: flex; align-items: flex-end; justify-content: space-between; gap: 24px;
  max-width: 1200px; margin: 0 auto 24px;
}
.td-hello { min-width: 0; }
.td-date {
  margin: 0 0 6px; font-size: 12px; font-weight: 600; letter-spacing: .06em;
  text-transform: uppercase; color: var(--text2);
}
.td-hello h1 { margin: 0; font-size: 28px; font-weight: 700; line-height: 1.2; }
.td-summary { margin: 6px 0 0; min-height: 1.4em; font-size: 15px; color: var(--text2); }

.td-new {
  display: flex; align-items: flex-end; gap: 8px; flex: 0 1 440px; min-width: 260px;
  padding: 8px 8px 8px 14px; background: var(--surface);
  border: 1px solid var(--border); border-radius: 12px;
}
.td-new:focus-within { border-color: var(--accent); box-shadow: 0 0 0 3px color-mix(in srgb, var(--accent) 20%, transparent); }
.td-new textarea {
  flex: 1; min-width: 0; resize: none; border: none; outline: none; background: none;
  font: inherit; font-size: 15px; line-height: 22px; color: var(--text); padding: 5px 0;
}
.td-new textarea::placeholder { color: var(--text3); }
.td-send {
  display: inline-flex; align-items: center; justify-content: center; flex-shrink: 0;
  width: 32px; height: 32px; border: none; border-radius: 50%;
  background: var(--accent); color: #fff; cursor: pointer;
}
.td-send:disabled { opacity: .45; cursor: default; }
.td-send:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }

.td-cols {
  display: grid; grid-template-columns: minmax(0, 2fr) minmax(0, 1fr); gap: 20px; align-items: start;
  max-width: 1200px; margin: 0 auto;
}
.td-card {
  background: var(--surface); border: 1px solid var(--border); border-radius: 12px;
  padding: 18px 0 8px; min-width: 0;
}
.td-card-title { margin: 0 20px 10px; font-size: 16px; font-weight: 600; }
.td-sub { margin-left: 6px; font-size: 13px; font-weight: 400; color: var(--text2); }
.td-count { margin-left: 4px; font-size: 13px; font-weight: 400; color: var(--text2); }
.td-group {
  margin: 14px 20px 6px; font-size: 12px; font-weight: 600; letter-spacing: .08em;
  text-transform: uppercase; color: var(--text2);
}
.td-group
.td-attention { color: var(--attention); }
.td-info { color: var(--accent2); font-weight: 600; }
.td-btn {
  flex-shrink: 0; padding: 6px 14px; border: 1px solid var(--border); border-radius: 8px;
  background: var(--surface); color: var(--text); font: inherit; font-size: 14px; cursor: pointer;
}
.td-btn:hover:not(:disabled) { background: var(--hover); }
.td-btn:disabled { opacity: .55; cursor: default; }
.td-btn.td-quiet { border-color: transparent; color: var(--text2); }
.td-btn:focus-visible, .td-link:focus-visible, .td-more:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
.td-more {
  display: block; margin: 4px 20px 6px; padding: 6px 0; border: none; background: none;
  color: var(--accent2); font: inherit; font-size: 13px; cursor: pointer;
}
.td-more:hover { text-decoration: underline; }

.td-empty { display: flex; flex-direction: column; align-items: center; padding: 28px 24px 32px; text-align: center; }
.td-check {
  display: inline-flex; align-items: center; justify-content: center; width: 52px; height: 52px; border-radius: 50%;
  background: color-mix(in srgb, var(--accent) 14%, transparent); color: var(--accent2);
}
.td-empty-title { margin: 16px 0 4px; font-size: 17px; font-weight: 600; }
.td-empty-text { margin: 0; max-width: 460px; color: var(--text2); font-size: 14px; line-height: 1.5; }

.td-try { display: flex; flex-direction: column; align-items: center; gap: 10px; margin-top: 22px; }
.td-try-title {
  margin: 0 0 2px; font-size: 12px; font-weight: 600; letter-spacing: .08em; text-transform: uppercase; color: var(--text2);
}
.td-chip {
  display: inline-flex; align-items: center; gap: 8px; max-width: 100%;
  padding: 9px 18px; border: 1px solid var(--border); border-radius: 999px;
  background: var(--surface); color: var(--text); font: inherit; font-size: 14px; cursor: pointer; text-align: left;
}
.td-chip:hover { background: var(--hover); }
.td-chip:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
.td-chip .kwa-icon { color: var(--text2); }

.td-run { gap: 16px; }
.td-time { min-width: 48px; flex-shrink: 0; white-space: nowrap; font-size: 14px; font-variant-numeric: tabular-nums; color: var(--text2); }
.td-state-succeeded { color: var(--green); font-weight: 600; }
.td-state-failed { color: var(--red); font-weight: 600; }
.td-state-running { color: var(--accent2); font-weight: 600; }
.td-link {
  flex-shrink: 0; padding: 0; border: none; background: none; cursor: pointer;
  color: var(--accent2); font: inherit; font-size: 14px; text-decoration: underline;
}
.td-sched-empty { padding: 0 20px 12px; }
.td-side { display: flex; flex-direction: column; gap: 20px; min-width: 0; }
.td-mem-body { padding: 0 20px 10px; font-size: 14px; line-height: 1.55; color: var(--text2); }
.td-mem-body p { margin: 0 0 10px; }
.td-mem-learn { display: flex; align-items: center; justify-content: space-between; gap: 12px; margin: 0 0 10px; color: var(--text) !important; }
.td-mem-learn .td-btn { flex-shrink: 0; }
.td-mem-off { color: var(--text) !important; font-weight: 600; }
.td-mem-switch {
  display: flex; align-items: center; justify-content: space-between; gap: 12px;
  margin: 4px 0 10px; padding-top: 12px; border-top: 1px solid var(--border); color: var(--text);
}
.td-mem-head { display: flex; align-items: center; justify-content: space-between; padding-right: 20px; }
.td-mem-head .td-card-title { margin-bottom: 10px; }
.td-outlook .td-card-title { display: flex; align-items: center; gap: 8px; }
.td-seg {
  display: flex; margin: 0 20px; padding: 3px; gap: 2px;
  border-radius: 9px; background: var(--surface2);
}
.td-seg-btn {
  flex: 1; padding: 7px 8px; border: none; border-radius: 7px; background: none;
  color: var(--text2); font: inherit; font-size: 13.5px; white-space: nowrap; cursor: pointer;
}
.td-seg-btn:hover { color: var(--text); }
.td-seg-btn[aria-pressed='true'] { background: var(--surface); color: var(--text); font-weight: 600; box-shadow: 0 1px 2px rgba(0, 0, 0, 0.12); }
.td-seg-btn:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; }
.td-outlook-note { margin: 10px 20px 14px; color: var(--text2); font-size: 13px; line-height: 1.45; }
.td-mem-empty { margin: 0; padding: 0 20px 12px; color: var(--text2); font-size: 14px; }
.td-note { align-items: flex-start; }
.td-note-text { font-size: 14.5px; line-height: 1.35; }
.td-note-meta { margin-top: 4px; font-size: 12.5px; color: var(--text2); }
.td-kind {
  display: inline-block; margin-right: 6px; padding: 1px 7px; border-radius: 999px;
  font-size: 11.5px; font-weight: 600; background: var(--surface3); color: var(--text);
}
.td-kind.preference { background: color-mix(in srgb, var(--accent) 16%, transparent); color: var(--accent2); }
.td-kind.decision { background: color-mix(in srgb, var(--folder-purple) 18%, transparent); color: var(--folder-purple); }
.td-kind.td-internal { background: color-mix(in srgb, var(--red) 12%, transparent); color: var(--red); }
.td-forget { text-decoration: none; color: var(--text2); font-size: 13px; }
.td-forget:hover { color: var(--text); text-decoration: underline; }
.td-accept { color: var(--accent2); font-weight: 600; }
.td-sched-empty p { margin: 0 0 8px; color: var(--text2); font-size: 14px; }

/* As in the chat header. */
.hamburger-btn {
  display: none; align-self: flex-start;
  width: 38px; height: 38px; flex-shrink: 0; padding: 0;
  flex-direction: column; justify-content: center; align-items: center; gap: 4px;
  background: none; border: 1px solid var(--border); border-radius: 8px; cursor: pointer;
}
.hamburger-btn:hover { background: var(--surface2); border-color: var(--text2); }
.hamburger-btn span { display: block; width: 18px; height: 2px; background: var(--text); border-radius: 2px; }

@media (max-width: 1000px) {
  .td-head { flex-direction: column; align-items: stretch; }
  .td-new { flex-basis: auto; min-width: 0; }
}
@media (max-width: 768px) {
  #today-view { padding: 12px calc(12px + var(--titlebar-right)) 24px calc(12px + var(--header-inset-left, 0px)); }
  .hamburger-btn { display: inline-flex; }
  .td-head { gap: 12px; }
  .td-hello h1 { font-size: 24px; }
  .td-cols { grid-template-columns: minmax(0, 1fr); }
}
</style>

<style>
/* The rows, here and in ReminderRow. */
#today-view .td-rows { list-style: none; margin: 0; padding: 0; }
#today-view .td-row {
  display: flex; align-items: center; gap: 12px;
  padding: 12px 20px; border-top: 1px solid var(--border);
}
#today-view .td-lead { display: inline-flex; align-items: center; justify-content: center; width: 20px; flex-shrink: 0; }
#today-view .td-text { flex: 1; min-width: 0; }
#today-view .td-title { font-size: 15px; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
#today-view .td-details {
  margin-top: 2px; font-size: 13px; color: var(--text2);
  overflow: hidden; text-overflow: ellipsis; white-space: nowrap;
}
#today-view .td-details .kwa-icon { display: inline-block; vertical-align: -2px; }
#today-view .td-attention { color: var(--attention); }
#today-view strong.td-attention { font-weight: 600; }
#today-view .td-actions { display: flex; align-items: center; gap: 8px; flex-shrink: 0; }
@media (max-width: 768px) {
  /* A row's buttons go under its text. */
  #today-view .td-needs .td-row { flex-wrap: wrap; row-gap: 8px; }
  #today-view .td-needs .td-row .td-text { flex-basis: calc(100% - 32px); }
  #today-view .td-needs .td-row > .td-btn, #today-view .td-needs .td-actions { margin-left: 32px; }
}
</style>
