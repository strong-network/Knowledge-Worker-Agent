<!-- Copyright 2026 Citrix Systems, Inc. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

<script setup lang="ts">
import { ref, onMounted, onBeforeUnmount } from 'vue'
import { fetchWorkspaceUpdate, dismissWorkspaceUpdate, type WorkspaceUpdate } from '../api'

// Shown while the platform has a newer image for this workspace. The update
// itself happens in the SecurSpaces console, which restarts the workspace.
// Many people keep the app open all day, so it checks again every half hour
// while it's on screen.
const CHECK_EVERY = 30 * 60 * 1000

const update = ref<WorkspaceUpdate | null>(null)
let lastCheck = 0
let timer: number | undefined

async function check() {
  if (document.visibilityState !== 'visible') return
  lastCheck = Date.now()
  try {
    const u = await fetchWorkspaceUpdate()
    update.value = u.available ? u : null
  } catch { /* the app shows its own message when the backend is down */ }
}

function onVisible() {
  if (document.visibilityState === 'visible' && Date.now() - lastCheck >= CHECK_EVERY) check()
}

async function dismiss() {
  const id = update.value?.id
  if (!id) return
  update.value = null
  try {
    await dismissWorkspaceUpdate(id)
  } catch (e) {
    ;(window as any).showToast?.(e instanceof Error ? e.message : String(e))
  }
}

onMounted(() => {
  check()
  timer = window.setInterval(check, CHECK_EVERY)
  document.addEventListener('visibilitychange', onVisible)
})
onBeforeUnmount(() => {
  window.clearInterval(timer)
  document.removeEventListener('visibilitychange', onVisible)
})
</script>

<template>
  <div v-if="update" class="update-banner" role="status">
    <div class="ub-icon" aria-hidden="true">⬆</div>
    <div class="ub-msg">
      <strong>A new version of your workspace is ready</strong>
      <span>
        Update it in the SecurSpaces console<template v-if="update.tag"> to get {{ update.tag }}</template>.
        Updating restarts the workspace, so let any running chats finish first.
      </span>
    </div>
    <a
      v-if="update.console_url"
      class="ub-btn"
      :href="update.console_url"
      target="_blank"
      rel="noopener noreferrer"
    >Open SecurSpaces console</a>
    <button class="ub-close" aria-label="Dismiss" title="Dismiss" @click="dismiss">×</button>
  </div>
</template>

<style scoped>
.update-banner {
  display: flex; align-items: center; gap: 12px; flex-shrink: 0;
  padding: 10px calc(16px + var(--titlebar-right)) 10px calc(16px + var(--header-inset-left, 0px));
  background: rgba(31, 111, 235, 0.08);
  border-bottom: 1px solid rgba(31, 111, 235, 0.30);
  color: var(--text);
}
.ub-icon { font-size: 16px; color: var(--accent, #1f6feb); }
.ub-msg { display: flex; flex-direction: column; gap: 2px; flex: 1; min-width: 0; }
.ub-msg strong { font-size: 13px; }
.ub-msg span { font-size: 12px; color: var(--text2); overflow-wrap: anywhere; }
.ub-btn {
  padding: 7px 14px; flex-shrink: 0;
  background: var(--accent, #1f6feb); color: #fff;
  border-radius: 6px; text-decoration: none;
  font-size: 13px; font-weight: 600;
  transition: background .15s;
}
.ub-btn:hover { background: var(--accent-hover, #388bfd); }
.ub-close {
  background: none; border: none; color: var(--text2); cursor: pointer;
  font-size: 18px; line-height: 1; padding: 0 4px;
}
.ub-close:hover { color: var(--text); }
@media (max-width: 768px) {
  .update-banner { flex-wrap: wrap; }
  .ub-msg { flex-basis: calc(100% - 60px); }
  .ub-btn { width: 100%; order: 3; text-align: center; }
}
</style>
