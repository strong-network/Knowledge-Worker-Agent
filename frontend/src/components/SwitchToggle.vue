<!-- Copyright 2026 Citrix Systems, Inc. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

<script setup lang="ts">
// An on/off switch: a checkbox with the switch role, drawn as a track.
defineProps<{ modelValue: boolean; label: string; disabled?: boolean }>()
defineEmits<{ 'update:modelValue': [value: boolean] }>()
</script>

<template>
  <label class="kwa-switch">
    <input
      type="checkbox"
      role="switch"
      :checked="modelValue"
      :aria-checked="modelValue"
      :aria-label="label"
      :disabled="disabled"
      @change="$emit('update:modelValue', ($event.target as HTMLInputElement).checked)"
    />
    <span class="kwa-track" aria-hidden="true"></span>
  </label>
</template>

<style scoped>
.kwa-switch { position: relative; display: inline-flex; align-items: center; cursor: pointer; flex-shrink: 0; }
.kwa-switch input { position: absolute; opacity: 0; width: 0; height: 0; }
.kwa-track {
  position: relative; display: block; width: 38px; height: 22px; border-radius: 999px;
  background: var(--surface3); border: 1px solid var(--border);
  transition: background .12s, border-color .12s;
}
.kwa-track::after {
  content: ''; position: absolute; top: 2px; left: 2px; width: 16px; height: 16px;
  border-radius: 50%; background: var(--text3); transition: transform .12s, background .12s;
}
.kwa-switch input:checked + .kwa-track { background: var(--accent); border-color: var(--accent); }
.kwa-switch input:checked + .kwa-track::after { transform: translateX(16px); background: #fff; }
.kwa-switch input:disabled + .kwa-track { opacity: .55; cursor: default; }
.kwa-switch input:focus-visible + .kwa-track { outline: 2px solid var(--accent); outline-offset: 2px; }
</style>
