<!-- Copyright 2026 Citrix Systems, Inc. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

<script setup lang="ts">
// A short message at the top right. With an action, such as Undo, it stays a
// little longer and takes clicks.
import { ref } from 'vue'

export interface ToastAction { label: string; run: () => void }

const message = ref('')
const visible = ref(false)
const action = ref<ToastAction | null>(null)
let timeout: ReturnType<typeof setTimeout> | null = null

function show(msg: string, duration?: number, act?: ToastAction) {
  message.value = msg
  action.value = act ?? null
  visible.value = true
  if (timeout) clearTimeout(timeout)
  timeout = setTimeout(() => { visible.value = false; action.value = null }, duration ?? (act ? 6000 : 3500))
}

function runAction() {
  const a = action.value
  visible.value = false
  action.value = null
  a?.run()
}

// Expose globally
;(window as any).showToast = show
defineExpose({ show })
</script>

<template>
  <div id="toast" :class="{ show: visible, actionable: !!action }" role="status">
    <span>{{ message }}</span>
    <button v-if="action" type="button" class="toast-action" @click="runAction">{{ action.label }}</button>
  </div>
</template>

<style scoped>
#toast { display: flex; align-items: center; gap: 12px; }
#toast.show.actionable { pointer-events: auto; }
.toast-action {
  flex-shrink: 0; padding: 2px 4px; border: none; background: none; cursor: pointer;
  color: var(--accent2); font: inherit; font-weight: 600;
}
.toast-action:hover { text-decoration: underline; }
.toast-action:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; border-radius: 4px; }
</style>
