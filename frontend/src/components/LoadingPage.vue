<!-- Copyright 2026 Citrix Systems, Inc. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

<script setup lang="ts">
// Covers the app while it loads. `starting` says the server itself isn't ready
// yet, which can take minutes, so the page then explains the wait.
defineProps<{ starting?: boolean }>()
</script>

<template>
  <div class="loading-page" role="status">
    <div class="lp-content">
      <!-- The app's robot mark, inlined as in BackendDownPage: the server may
           not answer yet. -->
      <svg class="lp-icon" viewBox="0 0 227 227" aria-hidden="true">
        <g fill="none" stroke="currentColor" stroke-width="8" stroke-linecap="round" stroke-linejoin="round">
          <circle class="lp-track" cx="113.5" cy="113.5" r="96" stroke-width="8.5"/>
          <circle class="lp-sweep" cx="113.5" cy="113.5" r="96" stroke-width="8.5" pathLength="100"/>
          <g class="lp-robot">
            <path d="M113.5 48.5V73.5"/>
            <circle class="lp-antenna" cx="113.5" cy="48.5" r="9.5" fill="currentColor" stroke="none"/>
            <rect x="45" y="104.5" width="20" height="29" rx="7" fill="var(--bg)"/>
            <rect x="162" y="104.5" width="20" height="29" rx="7" fill="var(--bg)"/>
            <rect x="59" y="73.5" width="109" height="89" rx="30" fill="var(--bg)"/>
            <g class="lp-eyes" fill="currentColor" stroke="none">
              <circle cx="90.5" cy="113.5" r="9"/>
              <circle cx="136.5" cy="113.5" r="9"/>
            </g>
          </g>
        </g>
      </svg>
      <template v-if="starting">
        <h1>Starting Knowledge Worker Agent</h1>
        <p>This can take a few minutes the first time.</p>
      </template>
      <span v-else class="lp-label">Loading…</span>
    </div>
  </div>
</template>

<style scoped>
.loading-page {
  position: fixed;
  inset: 0;
  z-index: 9000;
  display: flex;
  align-items: center;
  justify-content: center;
  padding: 24px;
  background: var(--bg);
  color: var(--text);
  text-align: center;
}
/* Held back a moment, so a quick load doesn't flash it. */
.lp-content { animation: lp-in .3s ease-out .2s both; }
.lp-icon { display: block; width: 96px; height: 96px; margin: 0 auto 18px; overflow: visible; }
.lp-content h1 { font-size: 20px; margin-bottom: 8px; }
.lp-content p, .lp-label { color: var(--text2); font-size: 14px; line-height: 1.5; }

.lp-track { opacity: .15; }
.lp-sweep {
  stroke: var(--accent);
  stroke-dasharray: 25 75;
  transform-origin: 113.5px 113.5px;
  animation: lp-spin 1.4s linear infinite;
}
.lp-robot { animation: lp-bob 2.4s ease-in-out infinite; }
.lp-antenna { animation: lp-glow 1.2s ease-in-out infinite alternate; }
.lp-eyes { transform-origin: 113.5px 113.5px; animation: lp-look 4.8s ease-in-out infinite; }

@keyframes lp-in { from { opacity: 0; } }
@keyframes lp-spin { to { transform: rotate(360deg); } }
@keyframes lp-bob { 50% { transform: translateY(-4px); } }
@keyframes lp-glow { to { fill: var(--accent); } }
@keyframes lp-look {
  0%, 20%, 90%, 100% { transform: none; }
  28%, 42% { transform: translateX(-9px); }
  50%, 64% { transform: translateX(9px); }
  72%, 80% { transform: none; }
  85% { transform: scaleY(.1); }
}

@media (prefers-reduced-motion: reduce) {
  .lp-content, .lp-sweep, .lp-robot, .lp-antenna, .lp-eyes { animation: none; }
}
</style>
