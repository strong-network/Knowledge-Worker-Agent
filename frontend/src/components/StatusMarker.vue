<!-- Copyright 2026 Citrix Systems, Inc. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

<script setup lang="ts">
// A chat's state on its tab and its row in the chat list: an orange dot when it
// needs the user, a turning ring while it works, a blue dot for a result not
// seen yet. Shape tells them apart as well as color, and each has a name.
import { STATE_LABELS, type ChatState } from '../stores/status'

defineProps<{ state: ChatState }>()
</script>

<template>
  <svg
    v-if="state"
    class="status-marker"
    :class="state"
    viewBox="0 0 12 12"
    width="12"
    height="12"
    role="img"
    :aria-label="STATE_LABELS[state]"
  >
    <template v-if="state === 'running'">
      <circle class="track" cx="6" cy="6" r="4.25" fill="none" stroke-width="1.75" />
      <path class="arc" d="M6 1.75a4.25 4.25 0 0 1 4.25 4.25" fill="none" stroke-width="1.75" stroke-linecap="round" />
    </template>
    <circle v-else cx="6" cy="6" r="3.5" />
  </svg>
</template>

<style scoped>
.status-marker { display: block; flex-shrink: 0; }
.waiting circle { fill: var(--orange); }
.new circle { fill: var(--accent); }
.running .track { stroke: color-mix(in srgb, var(--accent) 30%, transparent); }
.running .arc { stroke: var(--accent); }
.running { animation: statusSpin .9s linear infinite; }
@media (prefers-reduced-motion: reduce) {
  .running { animation: none; }
}
@keyframes statusSpin { to { transform: rotate(360deg); } }
</style>
