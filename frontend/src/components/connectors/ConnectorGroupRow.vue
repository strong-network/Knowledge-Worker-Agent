<!-- Copyright 2026 Citrix Systems, Inc. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

<script setup lang="ts">
// The connectors that sign in with one Microsoft app, as one row: one switch
// turns them all on or off, one sign-in covers them, and one Access sheet sets
// what the agent may do with each. Choose services lists them, each with a
// switch of its own.
import { computed } from 'vue'
import { useConnectorsStore, type ConnectorGroupEntry, type DecoratedConnector } from '../../stores/connectors'
import type { McpServer } from '../../api'
import { listNames as list, serviceName as shortName, statusLabel } from '../../utils/connectorStatus'

const props = defineProps<{ entry: ConnectorGroupEntry }>()
const emit = defineEmits<{
  (e: 'signin', server: McpServer): void
  (e: 'access', server: McpServer): void
}>()

const store = useConnectorsStore()

const g = computed(() => props.entry)
const status = computed(() => g.value.status)
const members = computed(() => g.value.members)
const on = computed(() => members.value.filter(m => m.server.enabled === true))
const open = computed({
  get: () => store.expanded[g.value.id] === true,
  set: v => { store.expanded[g.value.id] = v },
})
const busy = computed(() => store.busyEnable === g.value.id)

const services = computed(() => list(members.value.map(m => shortName(m.server))))
const desc = computed(() => {
  if (g.value.account && on.value.length && !g.value.failed) {
    return `Signed in as ${g.value.account} · ${on.value.length} of ${members.value.length} services on`
  }
  return services.value
})

const provisioned = computed(() => members.value.every(m => m.server.provisioned === true))

// Who signs in: a member that's on, so the sign-in covers every member that's on.
const primary = computed(() => (on.value[0] ?? members.value[0])!.server)
// Who the sign-in is kept for, to sign out of it.
const signedIn = computed(() => members.value.find(m => m.server.microsoft?.account)?.server)

const withAccess = computed(() => members.value.filter(m => store.accessOf(m.server.name)))
const accessLabel = computed(() => {
  const presets = new Set(withAccess.value.map(m => store.accessOf(m.server.name)!.preset))
  if (!presets.size) return ''
  if (presets.size > 1 || presets.has('custom')) return 'Custom'
  return presets.has('write') ? 'Read and write' : 'Read-only'
})
const accessPreset = computed(() =>
  accessLabel.value === 'Read-only' ? 'read' : accessLabel.value === 'Read and write' ? 'write' : 'custom')

// A member Microsoft refused alone, such as one whose API an administrator
// hasn't approved yet: the others work, and it's tried again by itself.
const refused = computed(() =>
  g.value.failed ? [] : on.value.filter(m => m.server.microsoft?.failed && m.status !== 'on'))

const bar = computed<'error' | 'signin' | 'refused' | null>(() => {
  if (store.rowError[g.value.id]) return 'error'
  if (status.value === 'needs-signin' && !store.dismissed[g.value.id]) return 'signin'
  if (refused.value.length) return 'refused'
  return null
})

function memberState(m: DecoratedConnector): string {
  if (m.server.enabled !== true) return 'Off'
  if (m.status === 'on') return 'On'
  if (m.status === 'connecting') return 'Connecting…'
  if (m.server.microsoft?.failed && !g.value.failed) return 'Not available'
  return 'Sign-in needed'
}

function onToggleClick(e: MouseEvent) {
  if (busy.value) e.preventDefault()
}

function onToggleChange() {
  if (!busy.value) void store.toggleGroup(g.value)
}

function onMemberToggle(m: DecoratedConnector, e: Event) {
  if (store.busyEnable) {
    e.preventDefault()
    return
  }
  void store.toggle(m.server)
}
</script>

<template>
  <div class="conn-row" :class="[`st-${status}`, { 'has-bar': !!bar }]">
    <div class="conn-grid">
      <div class="conn-mono" aria-hidden="true">{{ g.label.trim()[0]?.toUpperCase() || 'M' }}</div>

      <div class="conn-text">
        <div class="conn-title">
          <span class="conn-name">{{ g.label }}</span>
          <span
            v-if="provisioned"
            class="conn-tag"
            title="Provided by your organization. You choose whether it's on; its address and settings are managed centrally and can't be edited here."
          >Provided by IT</span>
          <span
            v-if="accessLabel"
            class="conn-tag access"
            :class="`a-${accessPreset}`"
            title="What the agent can do with these services. Choose Access to change it."
          >{{ accessLabel }}</span>
        </div>
        <div class="conn-desc" :title="desc">{{ desc }}</div>
      </div>

      <div class="conn-actions">
        <button
          v-if="signedIn"
          class="conn-link"
          :disabled="store.busyAuth === signedIn.name"
          @click="store.signOut(signedIn.name)"
        >{{ store.busyAuth === signedIn.name ? '…' : 'Sign out' }}</button>
        <button
          v-if="withAccess.length"
          class="conn-link"
          :aria-label="`Access for ${g.label}`"
          @click="emit('access', (withAccess.find(m => m.server.enabled) ?? withAccess[0])!.server)"
        >Access</button>
        <button
          class="conn-link"
          :aria-expanded="open"
          :aria-controls="`grp-${g.id}`"
          @click="open = !open"
        >{{ open ? 'Hide services' : 'Choose services' }}</button>

        <span class="conn-pill" :class="`p-${status}`">
          <i class="dot" aria-hidden="true"></i>{{ statusLabel(status) }}
        </span>

        <label class="conn-switch">
          <input
            type="checkbox"
            role="switch"
            :checked="status !== 'off'"
            :aria-checked="status !== 'off'"
            :aria-disabled="busy"
            :aria-label="status !== 'off' ? `Turn off ${g.label}` : `Turn on ${g.label}`"
            @click="onToggleClick"
            @change="onToggleChange"
          />
          <span class="conn-track" aria-hidden="true"></span>
        </label>
      </div>
    </div>

    <ul v-if="open" :id="`grp-${g.id}`" class="grp-members" :aria-label="`${g.label} services`">
      <li v-for="m in members" :key="m.server.name" class="grp-member">
        <span class="grp-text">
          <span class="grp-name">{{ shortName(m.server) }}</span>
          <span class="grp-desc" :title="m.server.description">{{ m.server.description }}</span>
        </span>
        <span class="grp-state" :class="`s-${m.status}`" :title="m.server.microsoft?.failed || undefined">{{ memberState(m) }}</span>
        <label class="conn-switch">
          <input
            type="checkbox"
            role="switch"
            :checked="m.server.enabled === true"
            :aria-checked="m.server.enabled === true"
            :aria-disabled="!!store.busyEnable"
            :aria-label="m.server.enabled ? `Turn off ${shortName(m.server)}` : `Turn on ${shortName(m.server)}`"
            @change="onMemberToggle(m, $event)"
          />
          <span class="conn-track" aria-hidden="true"></span>
        </label>
      </li>
    </ul>

    <div v-if="bar === 'error'" class="conn-bar err">
      <span class="conn-bar-text">{{ store.rowError[g.id] }}</span>
      <button class="conn-btn-ghost" @click="store.setRowError(g.id, '')">Dismiss</button>
    </div>

    <div v-else-if="bar === 'signin'" class="conn-bar warn">
      <span class="conn-bar-text">
        {{ g.failed || `One more step — sign in with your Microsoft work account. One sign-in covers every ${g.label} service that's on.` }}
      </span>
      <button class="conn-btn" @click="emit('signin', primary)">Sign in</button>
      <button class="conn-btn-ghost" @click="store.dismissed[g.id] = true">Later</button>
    </div>

    <div v-else-if="bar === 'refused'" class="conn-bar warn">
      <span class="conn-bar-text">
        {{ refused.length === 1
          ? `${shortName(refused[0]!.server)} isn't available yet: ${refused[0]!.server.microsoft?.failed}`
          : `${list(refused.map(m => shortName(m.server)))} aren't available yet: ${refused[0]!.server.microsoft?.failed}` }}
        Knowledge Worker Agent tries again every 15 minutes.
      </span>
    </div>
  </div>
</template>

<style scoped src="./connectorRow.css"></style>

<style scoped>
.grp-members {
  list-style: none; margin: 0; padding: 4px 12px 8px 58px;
  border-top: 1px solid var(--border);
}
.grp-member {
  display: grid; grid-template-columns: minmax(0, 1fr) auto auto; align-items: center; gap: 12px;
  padding: 6px 0;
}
.grp-member + .grp-member { border-top: 1px solid color-mix(in srgb, var(--border) 60%, transparent); }
.grp-text { min-width: 0; display: flex; flex-direction: column; }
.grp-name { font-size: 12px; font-weight: 600; color: var(--text); }
.grp-desc { font-size: 11px; color: var(--text2); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
.grp-state { font-size: 11px; color: var(--text3); white-space: nowrap; }
.grp-state.s-on { color: var(--green); }
.grp-state.s-connecting { color: var(--accent2); }
.grp-state.s-needs-signin { color: var(--orange); }

@media (max-width: 760px) {
  .grp-members { padding-left: 12px; }
}
</style>
