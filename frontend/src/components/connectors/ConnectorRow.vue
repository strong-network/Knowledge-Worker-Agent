<!-- Copyright 2026 Citrix Systems, Inc. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

<script setup lang="ts">
// One connector row. A vertical container: the grid row, then at
// most one contextual bar beneath it. The bar is the point of the redesign —
// turning on a connector that still needs credentials says so in place, rather
// than leaving it silently half-connected.
import { computed, ref } from 'vue'
import { useUiStore } from '../../stores/ui'
import { useConnectorsStore, type DecoratedConnector } from '../../stores/connectors'
import type { McpServer } from '../../api'
import {
  describeServer, displayName, helpText, isGithub, isOwned, isProvisioned,
  monogram, needsKey, oauthCapable, statusLabel,
} from '../../utils/connectorStatus'

const props = defineProps<{ entry: DecoratedConnector }>()
const emit = defineEmits<{
  (e: 'setup', server: McpServer): void
  (e: 'edit', server: McpServer): void
  (e: 'signin', server: McpServer): void
  (e: 'key', server: McpServer): void
  (e: 'access', server: McpServer): void
}>()

const ui = useUiStore()
const store = useConnectorsStore()

const s = computed(() => props.entry.server)
const status = computed(() => props.entry.status)
const name = computed(() => s.value.name)
const title = computed(() => displayName(s.value))
const desc = computed(() => {
  const account = s.value.microsoft?.account
  return status.value === 'on' && account ? `Signed in as ${account} · ${describeServer(s.value)}` : describeServer(s.value)
})

// A blocked connector explains itself when you try to turn it on, not before.
// It sits in the OFF group with everything else the user hasn't asked for, and
// an amber bar on every visit would be noise.
const revealed = ref(false)

const bar = computed<'error' | 'signin' | 'key' | 'setup' | null>(() => {
  if (store.rowError[name.value]) return 'error'
  if (status.value === 'needs-signin' && !store.dismissed[name.value]) return 'signin'
  if (status.value === 'needs-key') return 'key'
  if (status.value === 'needs-setup') return 'setup'
  if (status.value === 'blocked' && revealed.value) return 'setup'
  return null
})

const setupCopy = computed(() => {
  if (status.value === 'blocked') {
    return 'GitHub needs a personal access token before it can connect. Add one in Accounts, then switch it on.'
  }
  return helpText(s.value) || `${title.value} needs some setup before it can connect.`
})

const canSignOut = computed(() =>
  oauthCapable(s.value) && store.authed[name.value.trim().toLowerCase()] === true)
const hasKey = computed(() => needsKey(s.value) && s.value.key_saved === true)
const canRemove = computed(() => !isProvisioned(s.value) && !isOwned(s.value))

// GitHub's credential lives in Accounts, so that row points there instead.
// A provisioned connector gets no button at all: the backend refuses to
// rewrite it (409), and the platform config dir is recreated every boot, so
// an edit would silently undo itself. Its help text is the whole answer.
const canEdit = computed(() => !isGithub(s.value) && !isProvisioned(s.value) && !isOwned(s.value))

const busy = computed(() => store.busyEnable === name.value)

// Connectors whose tools KWA can list have an Access setting: which tools the
// agent may use.
const access = computed(() => store.accessOf(name.value))
const accessLabel = computed(() => {
  switch (access.value?.preset) {
    case 'read': return 'Read-only'
    case 'write': return 'Read and write'
    case 'custom': return 'Custom'
  }
  return ''
})
const accessTip = computed(() => {
  switch (access.value?.preset) {
    case 'read': return 'The agent can use only the tools that read.'
    case 'write': return 'The agent can use every tool, including those that make changes.'
    case 'custom': return 'The agent can use the tools you chose.'
  }
  return ''
})

function onToggleClick(e: MouseEvent) {
  // aria-disabled rather than disabled: the control stays focusable and
  // clickable so the answer ("add a token") is reachable, instead of being a
  // dead switch with a tooltip.
  if (status.value === 'blocked') {
    e.preventDefault()
    revealed.value = true
    return
  }
  if (busy.value) e.preventDefault()
}

function onToggleChange() {
  if (status.value === 'blocked' || busy.value) return
  store.toggle(s.value)
}

function signIn() {
  // The sheet renders inside the connectors modal. It used to
  // be its own top-level modal, which unmounted this list for the duration of
  // the sign-in — and the sign-in is exactly the moment the user most needs to
  // see the row they are fixing.
  emit('signin', s.value)
}

function openAccounts() {
  // Accounts is where the GitHub personal access token is entered — the only
  // credential that makes that server usable.
  ui.openModal('accounts')
}
</script>

<template>
  <div class="conn-row" :class="[`st-${status}`, { 'has-bar': !!bar }]">
    <div class="conn-grid">
      <div class="conn-mono" aria-hidden="true">{{ monogram(s) }}</div>

      <div class="conn-text">
        <div class="conn-title">
          <span class="conn-name">{{ title }}</span>
          <span
            v-if="isProvisioned(s)"
            class="conn-tag"
            title="Provided by your organization. You choose whether it's on; its address and settings are managed centrally and can't be edited here."
          >Provided by IT</span>
          <span v-if="accessLabel" class="conn-tag access" :class="`a-${access?.preset}`" :title="accessTip">{{ accessLabel }}</span>
        </div>
        <div class="conn-desc" :title="desc">{{ desc }}</div>
      </div>

      <div class="conn-actions">
        <button
          v-if="canSignOut"
          class="conn-link"
          :disabled="store.busyAuth === name"
          @click="store.signOut(name)"
        >{{ store.busyAuth === name ? '…' : 'Sign out' }}</button>
        <template v-if="hasKey">
          <button class="conn-link" @click="emit('key', s)">Replace key</button>
          <button
            class="conn-link danger"
            :disabled="store.busyAuth === name"
            @click="store.removeKey(s)"
          >{{ store.busyAuth === name ? '…' : 'Remove key' }}</button>
        </template>
        <button
          v-if="access"
          class="conn-link"
          :aria-label="`Access for ${title}`"
          @click="emit('access', s)"
        >Access</button>
        <button
          v-if="canEdit"
          class="conn-link"
          :aria-label="`Edit ${title}`"
          @click="emit('edit', s)"
        >Edit</button>
        <button v-if="canRemove" class="conn-link danger" @click="store.remove(name)">Remove</button>

        <span class="conn-pill" :class="`p-${status}`">
          <i class="dot" aria-hidden="true"></i>{{ statusLabel(status) }}
        </span>

        <label class="conn-switch">
          <input
            type="checkbox"
            role="switch"
            :checked="s.enabled === true"
            :aria-checked="s.enabled === true"
            :aria-disabled="status === 'blocked' || busy"
            :aria-label="s.enabled ? `Turn off ${title}` : `Turn on ${title}`"
            @click="onToggleClick"
            @change="onToggleChange"
          />
          <span class="conn-track" aria-hidden="true"></span>
        </label>
      </div>
    </div>

    <div v-if="bar === 'error'" class="conn-bar err">
      <span class="conn-bar-text">{{ store.rowError[name] }}</span>
      <button class="conn-btn-ghost" @click="store.setRowError(name, '')">Dismiss</button>
    </div>

    <div v-else-if="bar === 'signin'" class="conn-bar warn">
      <span class="conn-bar-text">
        {{ s.microsoft?.failed || `One more step — sign in with your ${title} account so the assistant can use it.` }}
      </span>
      <button class="conn-btn" @click="signIn">Sign in</button>
      <button class="conn-btn-ghost" @click="store.dismissed[name] = true">Later</button>
    </div>

    <div v-else-if="bar === 'key'" class="conn-bar warn">
      <span class="conn-bar-text">
        <template v-if="s.key_saved">
          {{ title }} didn't connect with the key you saved. Check that it's the whole key, or replace it.
        </template>
        <template v-else>{{ title }} needs your personal API key before it can connect.</template>
      </span>
      <button class="conn-btn" @click="emit('key', s)">{{ s.key_saved ? 'Replace key' : 'Add key' }}</button>
    </div>

    <div v-else-if="bar === 'setup'" class="conn-bar warn">
      <span class="conn-bar-text">
        {{ setupCopy }}
        <a
          v-if="s.helpUrl"
          :href="s.helpUrl"
          target="_blank"
          rel="noopener noreferrer"
        >How to set this up ↗</a>
      </span>
      <button v-if="isGithub(s)" class="conn-btn" @click="openAccounts">
        {{ store.githubReady ? 'Manage token' : 'Add GitHub token' }}
      </button>
      <button v-else-if="canEdit" class="conn-btn" @click="emit('setup', s)">Set up</button>
    </div>
  </div>
</template>

<style scoped src="./connectorRow.css"></style>
