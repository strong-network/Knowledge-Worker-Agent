<!-- Copyright 2026 Citrix Systems, Inc. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

<script setup lang="ts">
import { ref } from 'vue'
import { loginApiSession } from '../api'

const emit = defineEmits<{ authenticated: [] }>()

const token = ref('')
const busy = ref(false)
const error = ref('')

async function submit() {
  const value = token.value.trim()
  if (!value || busy.value) return
  busy.value = true
  error.value = ''
  try {
    await loginApiSession(value)
    token.value = ''
    emit('authenticated')
  } catch (err) {
    error.value = err instanceof Error && err.message ? err.message : 'Invalid API token'
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div id="api-auth">
    <form class="aa-card" @submit.prevent="submit">
      <svg class="aa-icon" viewBox="0 0 227 227" role="img" aria-label="Knowledge Worker Agent">
        <g fill="none" stroke="currentColor" stroke-width="8" stroke-linecap="round" stroke-linejoin="round">
          <circle cx="113.5" cy="113.5" r="96" stroke-width="8.5"/>
          <path d="M113.5 48.5V73.5"/>
          <circle cx="113.5" cy="48.5" r="9.5" fill="currentColor" stroke="none"/>
          <rect x="45" y="104.5" width="20" height="29" rx="7" fill="var(--surface)"/>
          <rect x="162" y="104.5" width="20" height="29" rx="7" fill="var(--surface)"/>
          <rect x="59" y="73.5" width="109" height="89" rx="30" fill="var(--surface)"/>
          <circle cx="90.5" cy="113.5" r="9" fill="currentColor" stroke="none"/>
          <circle cx="136.5" cy="113.5" r="9" fill="currentColor" stroke="none"/>
        </g>
      </svg>
      <h1>Sign in to Knowledge Worker Agent</h1>
      <p>This workspace requires an API token (<code>KWA_API_TOKEN</code>).</p>
      <label class="aa-label" for="kwa-api-token">API token</label>
      <input
        id="kwa-api-token"
        v-model="token"
        class="aa-input"
        type="password"
        autocomplete="current-password"
        spellcheck="false"
        placeholder="Paste your API token"
        :disabled="busy"
        autofocus
      />
      <p v-if="error" class="aa-error" role="alert">{{ error }}</p>
      <button class="aa-btn" type="submit" :disabled="busy || !token.trim()">
        {{ busy ? 'Checking…' : 'Sign in' }}
      </button>
    </form>
  </div>
</template>

<style scoped>
#api-auth {
  width: 100%;
  min-height: 100%;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 24px;
  background:
    radial-gradient(circle at top, rgba(3, 169, 241, .14), transparent 36%),
    var(--bg);
}
.aa-card {
  width: min(440px, 100%);
  padding: 32px;
  border: 1px solid var(--border);
  border-radius: 18px;
  background: var(--surface);
  color: var(--text);
  text-align: center;
  box-shadow: 0 24px 70px rgba(0,0,0,.18);
  display: flex;
  flex-direction: column;
}
.aa-icon { display: block; width: 56px; height: 56px; margin: 0 auto 14px; }
.aa-card h1 { font-size: 20px; margin-bottom: 8px; }
.aa-card p { color: var(--text2); line-height: 1.5; font-size: 13px; margin: 0; }
.aa-label {
  text-align: left;
  font-size: 12px;
  font-weight: 600;
  color: var(--text2);
  margin: 20px 0 6px;
}
.aa-input {
  width: 100%;
  padding: 10px 12px;
  border: 1px solid var(--border);
  border-radius: 8px;
  background: var(--bg);
  color: var(--text);
  font-size: 14px;
  font-family: inherit;
  box-sizing: border-box;
}
.aa-input:focus { outline: 2px solid var(--accent); outline-offset: 1px; }
.aa-error {
  margin-top: 10px !important;
  color: #dc2626 !important;
  font-size: 12px;
  text-align: left;
}
.aa-btn {
  margin-top: 16px;
  padding: 10px 16px;
  border: 0;
  border-radius: 8px;
  background: var(--accent);
  color: #fff;
  font-weight: 600;
  font-size: 14px;
  cursor: pointer;
}
.aa-btn:hover:not(:disabled) { background: var(--accent-h); }
.aa-btn:disabled { opacity: .6; cursor: not-allowed; }
</style>
