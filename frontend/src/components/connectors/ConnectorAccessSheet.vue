<!-- Copyright 2026 Citrix Systems, Inc. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

<script setup lang="ts">
// What the agent may do with a connector: only the tools that read, every
// tool, or a choice of tools. For connectors that share a Microsoft sign-in,
// one sheet covers them all. Turning on a tool that makes changes asks first.
import { computed, onMounted, ref } from 'vue'
import {
  fetchConnectorAccess, saveConnectorAccess,
  type AccessPreset, type AccessTool, type ConnectorAccess, type McpServer,
} from '../../api'
import { useConnectorsStore } from '../../stores/connectors'
import { displayName } from '../../utils/connectorStatus'
import { useModalDialog } from '../../composables/useModalDialog'
import AccessConfirm, { type ChangeGrant } from './AccessConfirm.vue'

const props = defineProps<{ server: McpServer }>()
const emit = defineEmits<{ (e: 'close'): void }>()

const store = useConnectorsStore()
const sheet = ref<HTMLElement | null>(null)
useModalDialog(() => sheet.value, { onClose: () => emit('close') })

// The connectors this sheet covers, as they were when it opened: the one it
// was opened from first, then the others that sign in with the same Microsoft
// app, whether or not they're on.
const groupId = props.server.group?.id
const names = (() => {
  if (!groupId) return [props.server.name]
  const others = store.servers
    .filter(s => s.name !== props.server.name && s.group?.id === groupId && store.accessOf(s.name))
    .map(s => s.name)
  return [props.server.name, ...others]
})()
const several = names.length > 1
const enabled = (name: string) => store.servers.find(s => s.name === name)?.enabled === true

interface Draft {
  info: ConnectorAccess
  allow: Set<string>
  // The quick choice last made, which the tools alone can't tell: when every
  // tool reads, Read-only and Read and write allow the same ones today, but
  // only Read and write allows tools the connector adds later.
  choice: 'read' | 'write' | null
  open: boolean
}
const drafts = ref<Draft[]>([])
const loading = ref(true)
const problem = ref('')
const saving = ref(false)
const confirming = ref<ChangeGrant[] | null>(null)

const readsOf = (i: ConnectorAccess) => new Set(i.tools.filter(t => t.reads).map(t => t.name))
const allOf = (i: ConnectorAccess) => new Set(i.tools.map(t => t.name))
const startOf = (i: ConnectorAccess) => (i.preset === 'write' ? allOf(i) : new Set(i.allow))
const same = (a: Set<string>, b: Set<string>) => a.size === b.size && [...a].every(x => b.has(x))
const capped = (d: Draft) => d.info.max === 'read'

onMounted(async () => {
  const results = await Promise.allSettled(names.map(fetchConnectorAccess))
  const out: Draft[] = []
  results.forEach((r, i) => {
    if (r.status === 'fulfilled') out.push({ info: r.value, allow: startOf(r.value), choice: null, open: !several })
    else problem.value = `Couldn't read the Access setting of ${names[i]}: ${r.reason?.message || r.reason}`
  })
  drafts.value = out
  loading.value = false
})

// The quick choice made, or the saved setting while the tools are as saved;
// otherwise any combination other than the two quick choices is Custom.
function presetOf(d: Draft): AccessPreset {
  if (d.choice) return d.choice
  if (same(d.allow, startOf(d.info))) return d.info.preset
  if (same(d.allow, readsOf(d.info))) return 'read'
  if (!capped(d) && same(d.allow, allOf(d.info))) return 'write'
  return 'custom'
}

function setPreset(d: Draft, p: 'read' | 'write') {
  if (p === 'write' && capped(d)) return
  d.allow = p === 'read' ? readsOf(d.info) : allOf(d.info)
  d.choice = p
}

function setAll(p: 'read' | 'write') {
  for (const d of drafts.value) setPreset(d, p)
}

function toggleTool(d: Draft, t: AccessTool) {
  const next = new Set(d.allow)
  if (next.has(t.name)) next.delete(t.name)
  else next.add(t.name)
  d.allow = next
  d.choice = null
}

const reads = (d: Draft) => d.info.tools.filter(t => t.reads)
const writes = (d: Draft) => d.info.tools.filter(t => !t.reads)

function changed(d: Draft): boolean {
  const p = presetOf(d)
  if (p !== d.info.preset) return true
  return p === 'custom' && !same(d.allow, startOf(d.info))
}
const anyChanged = computed(() => drafts.value.some(changed))

function list(items: string[]): string {
  if (items.length < 2) return items.join('')
  return `${items.slice(0, -1).join(', ')} and ${items[items.length - 1]}`
}

// What saving would newly let the agent do, per connector.
function grants(): ChangeGrant[] {
  const out: ChangeGrant[] = []
  for (const d of drafts.value) {
    if (!changed(d)) continue
    const before = startOf(d.info)
    const added = writes(d).filter(t => d.allow.has(t.name) && !before.has(t.name))
    if (!added.length && !(presetOf(d) === 'write' && d.info.preset !== 'write')) continue
    const what = presetOf(d) === 'write' && d.info.changes
      ? d.info.changes
      : added.length
        ? `use ${list(added.map(t => t.title || t.name))}`
        : 'use all of its tools, including ones it adds later'
    out.push({ label: d.info.label || d.info.name, what })
  }
  return out
}

function save() {
  if (!anyChanged.value || saving.value) return
  const g = grants()
  if (g.length) confirming.value = g
  else void commit()
}

async function commit() {
  confirming.value = null
  saving.value = true
  problem.value = ''
  const failed: string[] = []
  for (const d of drafts.value.filter(changed)) {
    try {
      const p = presetOf(d)
      d.info = await saveConnectorAccess(d.info.name, p, p === 'custom' ? [...d.allow] : undefined)
      d.allow = startOf(d.info)
      d.choice = null
    } catch (e: any) {
      failed.push(`${d.info.label || d.info.name}: ${e.message || e}`)
    }
  }
  saving.value = false
  await store.loadAccess()
  if (failed.length) {
    problem.value = `Some settings weren't saved. ${failed.join(' ')}`
    return
  }
  ;(window as any).showToast?.('Access saved. It applies from your next message.')
  emit('close')
}

function firstSentence(text?: string): string {
  if (!text) return ''
  const s = text.replace(/\s+/g, ' ').trim()
  const end = s.search(/[.!?](\s|$)/)
  const cut = end > 0 ? s.slice(0, end + 1) : s
  return cut.length > 160 ? `${cut.slice(0, 157).trimEnd()}…` : cut
}

const title = computed(() => (several ? `Access for ${props.server.group?.label || 'your Microsoft connectors'}` : `Access for ${displayName(props.server)}`))
const presetName: Record<AccessPreset, string> = { read: 'Read-only', write: 'Read and write', custom: 'Custom' }
</script>

<template>
  <div ref="sheet" class="as-sheet" role="dialog" aria-modal="true" aria-labelledby="as-title">
    <header class="as-head">
      <h3 id="as-title">{{ title }}</h3>
      <p>
        Choose what the agent can do. Tools that read can't change anything. Tools that make changes
        act as you, without asking first.
      </p>
      <div v-if="several && drafts.length" class="as-all" role="group" aria-label="Set every connector">
        <span>Set all to:</span>
        <button type="button" class="as-chip" @click="setAll('read')">Read-only</button>
        <button type="button" class="as-chip" @click="setAll('write')">Read and write</button>
      </div>
    </header>

    <div class="as-body">
      <p v-if="loading" class="as-state" role="status">Reading the connectors' tools…</p>
      <p v-if="problem" class="as-problem" role="alert">{{ problem }}</p>

      <section v-for="d in drafts" :key="d.info.name" class="as-conn" :aria-labelledby="`as-name-${d.info.name}`">
        <div class="as-conn-head">
          <div class="as-conn-text">
            <h4 :id="`as-name-${d.info.name}`">{{ d.info.label || d.info.name }}</h4>
            <span class="as-count">
              {{ reads(d).length }} {{ reads(d).length === 1 ? 'tool reads' : 'tools read' }},
              {{ writes(d).length }} {{ writes(d).length === 1 ? 'makes' : 'make' }} changes
            </span>
          </div>
          <div class="as-choice">
            <span class="as-seg" role="radiogroup" :aria-label="`Access for ${d.info.label || d.info.name}`">
            <button
              type="button" role="radio" :aria-checked="presetOf(d) === 'read'"
              :class="{ on: presetOf(d) === 'read' }" @click="setPreset(d, 'read')"
            >Read-only</button>
            <button
              type="button" role="radio" :aria-checked="presetOf(d) === 'write'"
              :class="{ on: presetOf(d) === 'write' }" :aria-disabled="capped(d) || undefined"
              :title="capped(d) ? 'Your administrator allows read-only access to this connector.' : undefined"
              @click="setPreset(d, 'write')"
            >Read and write</button>
            </span>
            <span v-if="presetOf(d) === 'custom'" class="as-custom">Custom</span>
          </div>
        </div>
        <p v-if="capped(d)" class="as-note">Your administrator allows read-only access to this connector.</p>
        <p v-if="d.info.list_error" class="as-note warn">{{ d.info.list_error }}</p>
        <p v-if="!d.info.tools.length" class="as-note">
          {{ enabled(d.info.name) ? "Its tools show here once you've signed in." : "Its tools show here once it's on and signed in." }}
        </p>

        <button
          v-if="d.info.tools.length"
          type="button" class="as-toggle" :aria-expanded="d.open"
          @click="d.open = !d.open"
        >{{ d.open ? 'Hide tools' : 'Choose tools' }}</button>

        <div v-if="d.open && d.info.tools.length" class="as-tools">
          <fieldset v-if="reads(d).length">
            <legend>Reads</legend>
            <label v-for="t in reads(d)" :key="t.name" class="as-tool" :title="t.description">
              <input type="checkbox" :checked="d.allow.has(t.name)" @change="toggleTool(d, t)" />
              <span class="as-tool-text">
                <span class="as-tool-name">{{ t.title || t.name }}</span>
                <span v-if="t.description" class="as-tool-desc">{{ firstSentence(t.description) }}</span>
              </span>
            </label>
          </fieldset>
          <fieldset v-if="writes(d).length">
            <legend>Makes changes</legend>
            <label v-for="t in writes(d)" :key="t.name" class="as-tool" :title="t.description">
              <input
                type="checkbox" :checked="d.allow.has(t.name)" :disabled="capped(d)"
                @change="toggleTool(d, t)"
              />
              <span class="as-tool-text">
                <span class="as-tool-name">{{ t.title || t.name }}</span>
                <span v-if="t.description" class="as-tool-desc">{{ firstSentence(t.description) }}</span>
                <span v-else-if="t.source === 'unknown'" class="as-tool-desc">Not known to only read, so it counts as making changes.</span>
              </span>
            </label>
          </fieldset>
        </div>
      </section>
    </div>

    <footer class="as-foot">
      <span class="as-summary" aria-live="polite">
        <template v-if="drafts.length === 1">{{ presetName[presetOf(drafts[0])] }}</template>
      </span>
      <button type="button" class="as-btn-ghost" @click="emit('close')">Cancel</button>
      <button type="button" class="as-btn" :disabled="!anyChanged || saving" @click="save">
        {{ saving ? 'Saving…' : 'Save' }}
      </button>
    </footer>

    <AccessConfirm v-if="confirming" :grants="confirming" @allow="commit" @cancel="confirming = null" />
  </div>
</template>

<style scoped>
/* The sign-in and key sheets' shell, so the three read as one family. */
.as-sheet {
  position: relative;
  width: 640px; max-width: 100%; max-height: 100%;
  display: flex; flex-direction: column;
  background: var(--surface); border: 1px solid var(--border); border-radius: 12px;
  box-shadow: 0 18px 48px rgba(0, 0, 0, .45);
}
.as-head { padding: 18px 20px 12px; border-bottom: 1px solid var(--border); }
.as-head h3 { font-size: 15px; font-weight: 700; margin: 0 0 4px; }
.as-head p { font-size: 12px; color: var(--text2); margin: 0; line-height: 1.5; }
.as-all { display: flex; align-items: center; gap: 6px; margin-top: 10px; font-size: 12px; color: var(--text2); }
.as-chip {
  background: var(--surface2); border: 1px solid var(--border); color: var(--text);
  padding: 4px 10px; border-radius: 999px; cursor: pointer; font-size: 12px;
}
.as-chip:hover { background: var(--surface3); }
.as-body { padding: 8px 20px 16px; overflow-y: auto; flex: 1; min-height: 0; }
.as-state { font-size: 13px; color: var(--text2); }
.as-problem {
  font-size: 12px; line-height: 1.5; margin: 8px 0; padding: 8px 10px; border-radius: 6px;
  background: color-mix(in srgb, var(--red) 9%, transparent);
  border: 1px solid color-mix(in srgb, var(--red) 35%, transparent);
}

.as-conn { padding: 12px 0; border-bottom: 1px solid var(--border); }
.as-conn:last-child { border-bottom: none; }
.as-conn-head { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; }
.as-conn-text { flex: 1; min-width: 160px; }
.as-conn-text h4 { font-size: 13px; font-weight: 600; margin: 0; }
.as-count { font-size: 11px; color: var(--text2); }
.as-choice { display: inline-flex; align-items: center; gap: 8px; }
.as-seg { display: inline-flex; }
.as-seg button {
  background: var(--surface); border: 1px solid var(--border); color: var(--text2);
  padding: 5px 12px; font-size: 12px; cursor: pointer;
}
.as-seg button:first-child { border-radius: 7px 0 0 7px; }
.as-seg button:last-child { border-radius: 0 7px 7px 0; border-left: none; }
.as-seg button.on { background: var(--accent); border-color: var(--accent); color: #fff; font-weight: 600; }
.as-seg button[aria-disabled="true"] { opacity: .5; cursor: not-allowed; }
.as-seg button:focus-visible, .as-toggle:focus-visible, .as-chip:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
.as-custom {
  font-size: 11px; font-weight: 600; padding: 2px 8px; border-radius: 999px;
  color: var(--accent2); border: 1px solid color-mix(in srgb, var(--accent) 40%, transparent);
}
.as-note { font-size: 12px; color: var(--text2); margin: 6px 0 0; line-height: 1.5; }
.as-note.warn { color: var(--orange); }
.as-toggle {
  margin-top: 6px; background: none; border: none; padding: 2px 0; cursor: pointer;
  color: var(--accent2); font-size: 12px; font-weight: 600;
}
.as-tools { display: grid; grid-template-columns: 1fr 1fr; gap: 12px; margin-top: 8px; }
.as-tools fieldset { border: none; margin: 0; padding: 0; min-width: 0; }
.as-tools legend { font-size: 11px; font-weight: 600; color: var(--text3); text-transform: uppercase; letter-spacing: .06em; margin-bottom: 4px; }
.as-tool { display: flex; align-items: flex-start; gap: 8px; padding: 4px 0; cursor: pointer; }
.as-tool input { margin-top: 2px; flex-shrink: 0; }
.as-tool-text { display: flex; flex-direction: column; min-width: 0; }
.as-tool-name { font-size: 12px; font-weight: 500; color: var(--text); overflow-wrap: anywhere; }
.as-tool-desc { font-size: 11px; color: var(--text2); line-height: 1.4; }

.as-foot {
  display: flex; align-items: center; justify-content: flex-end; gap: 8px;
  padding: 12px 20px; border-top: 1px solid var(--border);
  background: var(--surface2); border-radius: 0 0 12px 12px;
}
.as-summary { flex: 1; font-size: 12px; color: var(--text2); }
.as-btn {
  background: var(--accent); color: #fff; border: 1px solid transparent;
  padding: 7px 16px; border-radius: 7px; cursor: pointer; font-size: 13px; font-weight: 600;
}
.as-btn:hover:not(:disabled) { background: var(--accent-h); }
.as-btn:disabled { opacity: .5; cursor: not-allowed; }
.as-btn-ghost {
  background: var(--surface); border: 1px solid var(--border); color: var(--text2);
  padding: 7px 14px; border-radius: 7px; cursor: pointer; font-size: 13px;
}
.as-btn-ghost:hover { color: var(--text); background: var(--surface3); }

@media (max-width: 760px) {
  .as-sheet { width: 100%; }
  .as-tools { grid-template-columns: 1fr; }
}
</style>
