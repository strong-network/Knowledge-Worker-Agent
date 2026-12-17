<!-- Copyright 2026 Citrix Systems, Inc. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

<script setup lang="ts">
// Settings > Memory: every note KWA keeps about the user, to read, search,
// add, edit and forget, in two groups: About you, which every chat gets, and
// By topic, which a chat gets when a message matches a note's triggers; their
// Microsoft profile, with a switch; learning from the last 30 days of chats,
// once; what KWA proposes and uses only once the user accepts it (new notes
// about the user, changes to the user's own); what it changed on its own
// lately, with Undo; the switch; export; and forgetting everything.
import { computed, nextTick, onMounted, ref } from 'vue'
import type { MemoryNote } from '../../api'
import { MEMORY_EXPORT_URL } from '../../api'
import { useMemoryStore } from '../../stores/memory'
import { useSessionsStore } from '../../stores/sessions'
import { useUiStore } from '../../stores/ui'
import { KIND_LABELS, isAboutYou, noteDay, noteSource, noteUntil, proposalText, triggerList } from '../../utils/memoryNotes'
import SwitchToggle from '../SwitchToggle.vue'

const ui = useUiStore()
const memory = useMemoryStore()
const sessions = useSessionsStore()

onMounted(() => {
  void memory.load()
  void memory.loadHistory()
})
const showHistory = ref(false)
const changes = computed(() => memory.history.filter(c => !c.undone))
function changeText(c: (typeof changes.value)[number]): string {
  if (c.action === 'learned') return `Learned ${things(c.count || 0)} from your past chats`
  const note = c.note?.text || 'a note'
  if (c.action === 'replaced') return `Replaced “${c.replaced?.text || 'a note'}” with “${note}”`
  return `Added “${note}”`
}
const things = (n: number) => `${n} ${n === 1 ? 'thing' : 'things'}`
function changeFrom(c: (typeof changes.value)[number]): string {
  const title = c.action !== 'learned' && ((c.session_id && chatName(c.session_id)) || c.chat_title)
  const day = new Date(Date.parse(c.created_at)).toLocaleDateString(undefined, { day: 'numeric', month: 'short' })
  return title ? `From ${title} · ${day}` : day
}

const query = ref('')
const chatName = (id: string) => sessions.sessions.find(s => s.id === id)?.name
const shown = computed(() => {
  const q = query.value.trim().toLowerCase()
  return memory.notes.filter(n => n.state === 'active' && (!q || n.text.toLowerCase().includes(q)))
})
// The user's Microsoft profile, at the top of About you.
const ms = computed(() => memory.microsoft)
const showMicrosoft = computed(() => !query.value.trim() && (ms.value.available || !!ms.value.profile))
const msRows = computed(() => {
  const p = ms.value.profile
  if (!p || !ms.value.use) return []
  const manager = p.manager && (p.manager_title ? `${p.manager}, ${p.manager_title}` : p.manager)
  return [['Job title', p.title], ['Department', p.department], ['Manager', manager]].filter(r => r[1]) as [string, string][]
})
const msHint = computed(() => {
  if (!ms.value.use) return "Left out: KWA doesn't read or use your Microsoft profile."
  if (!ms.value.profile) return 'KWA reads your job title, department and manager from Microsoft 365 People.'
  return 'Kept current from Microsoft 365 People. Not used in chats you share.'
})

// Learning from past chats.
const learn = computed(() => memory.learn)
const showLearn = computed(() => memory.on && (learn.value.offered || learn.value.state === 'running' || learn.value.state === 'done'))
const learnPct = computed(() => (learn.value.chats ? Math.round(((learn.value.read || 0) / learn.value.chats) * 100) : 0))

const groups = computed(() => [
  { title: 'About you', hint: 'Every chat gets these.', list: shown.value.filter(isAboutYou),
    empty: 'Your role and how you want KWA to work in general show up here.' },
  { title: 'By topic', hint: 'A chat gets one when your message is about its topic.', list: shown.value.filter(n => !isAboutYou(n)),
    empty: 'How you want one kind of work done, and decisions you make, show up here.' },
])

// Adding or editing a note. Decisions and activities are always by topic.
const editing = ref<MemoryNote | 'new' | null>(null)
const formKind = ref<MemoryNote['kind']>('preference')
const formScope = ref<'about' | 'topic'>('about')
const formText = ref('')
const formTriggers = ref('')
const formInternal = ref(false)
const textInput = ref<HTMLInputElement | null>(null)
const canChooseScope = computed(() => formKind.value === 'preference' || formKind.value === 'fact')
const byTopic = computed(() => !canChooseScope.value || formScope.value === 'topic')

async function startAdd() {
  editing.value = 'new'
  formKind.value = 'preference'
  formScope.value = 'about'
  formText.value = ''
  formTriggers.value = ''
  formInternal.value = false
  await nextTick()
  textInput.value?.focus()
}
async function startEdit(n: MemoryNote) {
  editing.value = n
  formKind.value = n.kind
  formScope.value = n.scope === 'topic' ? 'topic' : 'about'
  formText.value = n.text
  formTriggers.value = n.triggers
  formInternal.value = !!n.internal
  await nextTick()
  textInput.value?.focus()
}
async function save() {
  const text = formText.value.trim()
  if (!text || !editing.value) return
  const note = {
    kind: formKind.value, text,
    scope: byTopic.value ? 'topic' as const : 'about' as const,
    triggers: byTopic.value ? formTriggers.value.trim() : undefined,
    internal: formInternal.value,
  }
  const ok = editing.value === 'new' ? await memory.add(note) : await memory.edit(editing.value, note)
  if (ok) editing.value = null
}

const confirming = ref(false)
async function forgetAll() {
  if (await memory.forgetAll()) {
    confirming.value = false
    ;(window as any).showToast?.('Forgot everything')
  }
}
</script>

<template>
  <div class="modal memory-modal" role="dialog" aria-labelledby="memory-title" @click.stop>
    <h2 id="memory-title">Memory</h2>
    <p class="modal-subtitle">
      Short notes KWA keeps about your preferences, your work and the decisions you make, so you don't have to
      repeat them. They come only from your chats, never from your mail, Teams messages or files.
    </p>

    <p v-if="!memory.available" class="mm-off">Your administrator has turned memory off.</p>
    <template v-else>
      <div class="mm-switch">
        <div>
          <div class="mm-switch-name">Let KWA remember things</div>
          <div class="mm-hint">
            {{ memory.on ? 'KWA keeps notes as you work, and uses them in new chats.' : "KWA isn't using or adding to its memory. Your notes stay here." }}
          </div>
        </div>
        <SwitchToggle :model-value="memory.on" label="Let KWA remember things" @update:model-value="memory.setOn($event)" />
      </div>

      <section v-if="showLearn" class="mm-learn" aria-live="polite">
        <template v-if="learn.state === 'running'">
          <div class="mm-switch-name">Learning from your past chats…</div>
          <div class="mm-hint">Chat {{ learn.read || 0 }} of {{ learn.chats }} · {{ things(learn.notes || 0) }} learned so far</div>
          <div class="mm-progress" role="progressbar" :aria-valuenow="learnPct" aria-valuemin="0" aria-valuemax="100"><span :style="{ width: `${learnPct}%` }" /></div>
        </template>
        <template v-else-if="learn.state === 'done'">
          <div class="mm-switch-name">{{ learn.notes ? `Learned ${things(learn.notes)} from your past chats` : 'Nothing lasting found in your past chats' }}</div>
          <div v-if="learn.notes" class="mm-hint">
            They're in your notes below, and those about you under Proposed notes. To take them all back, use Undo under
            Changes KWA made on its own.
          </div>
        </template>
        <template v-else>
          <div class="mm-learn-row">
            <div>
              <div class="mm-switch-name">Learn from your last {{ learn.days }} days</div>
              <div class="mm-hint">
                KWA reads what you wrote in your chats of the last {{ learn.days }} days, not the assistant's replies, and keeps
                up to 30 preferences, facts and decisions. It also reads your chats' names, to suggest what you do regularly.
                Notes about you wait for you to accept them. Your model provider gets the messages. You can undo it in one step.
              </div>
              <div v-if="learn.state === 'failed' && learn.error" class="mm-hint mm-learn-error">{{ learn.error }}</div>
            </div>
            <button type="button" class="btn btn-primary" @click="memory.startLearning()">{{ learn.state === 'failed' ? 'Try again' : 'Learn from my chats' }}</button>
          </div>
        </template>
      </section>

      <div class="mm-tools">
        <input v-model="query" type="search" class="mm-search" placeholder="Search your notes" aria-label="Search your notes" />
        <button type="button" class="btn btn-ghost" @click="startAdd">Add a note</button>
      </div>

      <section v-if="memory.proposals.length" class="mm-group mm-proposals">
        <h3>Proposed notes</h3>
        <p class="mm-empty">
          KWA noticed these in your chats: notes about you, which every chat would get, and changes to notes you wrote or
          asked for. It uses them only once you accept them.
        </p>
        <ul class="mm-list">
          <li v-for="n in memory.proposals" :key="n.id" class="mm-note">
            <div class="mm-text">
              <div>{{ n.text }}</div>
              <div class="mm-meta">
                <span class="mm-kind" :class="n.kind">{{ KIND_LABELS[n.kind] }}</span>
                <span v-if="n.internal" class="mm-kind mm-internal">Internal</span>
                {{ proposalText(n, memory.byId(n.replaces)) }} · {{ noteSource(n, chatName) }}
              </div>
            </div>
            <button type="button" class="mm-act mm-accept" :aria-label="`Accept: ${n.text}`" @click="memory.accept(n)">Accept</button>
            <button type="button" class="mm-act" :aria-label="`Dismiss: ${n.text}`" @click="memory.dismiss(n)">Dismiss</button>
          </li>
        </ul>
      </section>

      <form v-if="editing" class="mm-form" @submit.prevent="save">
        <div class="mm-form-row">
          <select v-model="formKind" aria-label="Kind">
            <option v-for="(label, k) in KIND_LABELS" :key="k" :value="k">{{ label }}</option>
          </select>
          <select v-if="canChooseScope" v-model="formScope" aria-label="Where it applies">
            <option value="about">About you</option>
            <option value="topic">By topic</option>
          </select>
          <input ref="textInput" v-model="formText" type="text" maxlength="200" placeholder="One sentence, such as: Write in US English" aria-label="Note" />
        </div>
        <div class="mm-form-row">
          <input v-if="byTopic" v-model="formTriggers" type="text" maxlength="200" placeholder="Comes up with, such as: docs, release notes" aria-label="Comes up with" />
          <span v-else class="mm-hint mm-form-hint">Every chat gets it.</span>
          <label class="mm-check"><input v-model="formInternal" type="checkbox" /> Internal</label>
          <button type="submit" class="btn btn-primary" :disabled="!formText.trim()">Save</button>
          <button type="button" class="btn btn-ghost" @click="editing = null">Cancel</button>
        </div>
        <p v-if="formInternal" class="mm-hint mm-form-note">KWA keeps it out of anything for people outside the company, and out of chats you share.</p>
      </form>

      <section v-for="group in groups" :key="group.title" class="mm-group">
        <h3>{{ group.title }}</h3>
        <p class="mm-group-hint">{{ group.hint }}</p>
        <div v-if="group.title === 'About you' && showMicrosoft" class="mm-ms">
          <div class="mm-ms-head">
            <div>
              <div class="mm-switch-name">From your Microsoft profile</div>
              <div class="mm-hint">{{ msHint }}</div>
            </div>
            <SwitchToggle :model-value="ms.use" label="Use my Microsoft profile" @update:model-value="memory.setMicrosoft($event)" />
          </div>
          <dl v-if="msRows.length" class="mm-ms-rows">
            <template v-for="[label, value] in msRows" :key="label"><dt>{{ label }}</dt><dd>{{ value }}</dd></template>
          </dl>
        </div>
        <p v-if="!group.list.length" class="mm-empty">{{ query ? 'No notes match.' : group.empty }}</p>
        <ul v-else class="mm-list">
          <li v-for="n in group.list" :key="n.id" class="mm-note">
            <div class="mm-text">
              <div>{{ n.text }}</div>
              <div class="mm-meta">
                <span class="mm-kind" :class="n.kind">{{ KIND_LABELS[n.kind] }}</span>
                <span v-if="n.internal" class="mm-kind mm-internal">Internal</span>
                {{ noteSource(n, chatName) }} · {{ noteDay(n) }}<template v-if="noteUntil(n)"> · {{ noteUntil(n) }}</template>
              </div>
              <div v-if="!isAboutYou(n) && triggerList(n).length" class="mm-meta">Comes up with: {{ triggerList(n).slice(0, 6).join(', ') }}</div>
            </div>
            <button type="button" class="mm-act" :aria-label="`Edit: ${n.text}`" @click="startEdit(n)">Edit</button>
            <button type="button" class="mm-act" :aria-label="`Forget: ${n.text}`" @click="memory.remove(n)">Forget</button>
          </li>
        </ul>
      </section>

      <section class="mm-group">
        <button type="button" class="mm-history-toggle" :aria-expanded="showHistory" @click="showHistory = !showHistory">
          {{ showHistory ? '▾' : '▸' }} Changes KWA made on its own ({{ changes.length }})
        </button>
        <template v-if="showHistory">
          <p v-if="!changes.length" class="mm-empty">No changes in the last 30 days.</p>
          <ul v-else class="mm-list">
            <li v-for="c in changes" :key="c.id" class="mm-note">
              <div class="mm-text">
                <div>{{ changeText(c) }}</div>
                <div class="mm-meta">{{ changeFrom(c) }}</div>
              </div>
              <button type="button" class="mm-act" :aria-label="`Undo: ${changeText(c)}`" @click="memory.undoChange(c)">Undo</button>
            </li>
          </ul>
        </template>
      </section>

      <div class="mm-bottom">
        <a class="btn btn-ghost" :href="MEMORY_EXPORT_URL" download="my-memory.md">Export my memory</a>
        <button type="button" class="btn btn-ghost mm-danger" :disabled="!memory.notes.length" @click="confirming = true">Forget everything</button>
      </div>
      <div v-if="confirming" class="mm-confirm" role="alertdialog" aria-label="Forget everything">
        <p>
          Forget all {{ memory.notes.length }} notes? This can't be undone. Backups of KWA's database from its last few
          starts keep a copy until they're replaced, within a few days.
        </p>
        <div class="mm-confirm-buttons">
          <button type="button" class="btn btn-ghost" @click="confirming = false">Cancel</button>
          <button type="button" class="btn btn-primary mm-danger-fill" @click="forgetAll">Forget everything</button>
        </div>
      </div>
    </template>

    <div class="modal-footer">
      <button class="btn btn-primary" @click="ui.closeModal()">Close</button>
    </div>
  </div>
</template>

<style scoped>
.memory-modal { max-width: 640px; }
.mm-off { margin: 12px 0; color: var(--text2); font-size: 14px; }
.mm-switch {
  display: flex; align-items: center; justify-content: space-between; gap: 16px;
  margin: 14px 0; padding: 12px 14px; border: 1px solid var(--border); border-radius: 10px; background: var(--surface2);
}
.mm-switch-name { font-size: 14px; font-weight: 600; }
.mm-hint { margin-top: 2px; font-size: 12.5px; color: var(--text2); }
.mm-tools { display: flex; gap: 8px; margin-bottom: 10px; }
.mm-search, .mm-form input, .mm-form select {
  padding: 8px 10px; border: 1px solid var(--border); border-radius: 8px;
  background: var(--surface2); color: var(--text); font: inherit; font-size: 13.5px;
}
.mm-search { flex: 1; min-width: 0; }
.mm-form { display: flex; flex-direction: column; gap: 8px; margin-bottom: 12px; }
.mm-form-row { display: flex; align-items: center; gap: 8px; }
.mm-form input { flex: 1; min-width: 0; }
.mm-form-hint { flex: 1; margin: 0; }
.mm-check { display: inline-flex; align-items: center; gap: 5px; font-size: 13.5px; white-space: nowrap; cursor: pointer; }
.mm-form-note { margin: -2px 0 0; }
.mm-group h3 { margin: 16px 0 6px; font-size: 13px; font-weight: 650; text-transform: uppercase; letter-spacing: .06em; color: var(--text2); }
.mm-empty { margin: 0; font-size: 13px; color: var(--text2); }
.mm-group-hint { margin: -2px 0 6px; font-size: 12.5px; color: var(--text2); }
.mm-list { list-style: none; margin: 0; padding: 0; }
.mm-note { display: flex; align-items: center; gap: 8px; padding: 9px 0; border-top: 1px solid var(--border); font-size: 14px; }
.mm-text { flex: 1; min-width: 0; }
.mm-meta { margin-top: 3px; font-size: 12.5px; color: var(--text2); }
.mm-kind {
  display: inline-block; margin-right: 6px; padding: 1px 7px; border-radius: 999px;
  font-size: 11.5px; font-weight: 600; background: var(--surface3); color: var(--text);
}
.mm-kind.preference { background: color-mix(in srgb, var(--accent) 16%, transparent); color: var(--accent2); }
.mm-kind.decision { background: color-mix(in srgb, var(--folder-purple) 18%, transparent); color: var(--folder-purple); }
.mm-kind.mm-internal { background: color-mix(in srgb, var(--red) 12%, transparent); color: var(--red); }
.mm-act {
  flex-shrink: 0; padding: 4px 8px; border: none; border-radius: 6px; background: none;
  color: var(--text2); font: inherit; font-size: 13px; cursor: pointer;
}
.mm-act:hover { background: var(--hover); color: var(--text); }
.mm-act:focus-visible { outline: 2px solid var(--accent); outline-offset: 1px; }
.mm-accept { color: var(--accent2); font-weight: 600; }
.mm-learn { margin: -2px 0 14px; padding: 12px 14px; border: 1px solid var(--border); border-radius: 10px; background: var(--surface2); }
.mm-learn-row { display: flex; align-items: center; gap: 14px; }
.mm-learn-row .btn { flex-shrink: 0; }
.mm-learn-error { color: var(--red); }
.mm-progress { height: 4px; margin-top: 8px; border-radius: 2px; background: var(--border); overflow: hidden; }
.mm-progress span { display: block; height: 100%; background: var(--accent); transition: width .4s; }
.mm-ms { margin-bottom: 4px; padding: 10px 0 8px; border-bottom: 1px solid var(--border); }
.mm-ms-head { display: flex; align-items: center; justify-content: space-between; gap: 14px; }
.mm-ms-rows { display: grid; grid-template-columns: max-content 1fr; gap: 3px 14px; margin: 8px 0 0; font-size: 14px; }
.mm-ms-rows dt { color: var(--text2); }
.mm-ms-rows dd { margin: 0; }
.mm-proposals { padding: 10px 14px 4px; border: 1px solid var(--border); border-radius: 10px; background: var(--surface2); }
.mm-proposals h3 { margin-top: 2px; }
.mm-history-toggle {
  margin-top: 16px; padding: 0; border: none; background: none; cursor: pointer;
  color: var(--text2); font: inherit; font-size: 13px; font-weight: 600;
}
.mm-history-toggle:hover { color: var(--text); }
.mm-bottom { display: flex; gap: 8px; margin-top: 18px; }
.mm-bottom a { text-decoration: none; }
.mm-danger { color: var(--red); }
.mm-confirm {
  margin-top: 12px; padding: 12px 14px; border: 1px solid var(--red); border-radius: 10px;
  background: color-mix(in srgb, var(--red) 7%, transparent); font-size: 13.5px;
}
.mm-confirm p { margin: 0 0 10px; }
.mm-confirm-buttons { display: flex; justify-content: flex-end; gap: 8px; }
.mm-danger-fill { background: var(--red); border-color: var(--red); }
</style>
