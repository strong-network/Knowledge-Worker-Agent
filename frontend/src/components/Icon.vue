<!-- Copyright 2026 Citrix Systems, Inc. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

<script lang="ts">
// The chat list's, the tabs' and their menus' icons: 16-unit outlines drawn
// with the text's colour, so they follow the theme.
const PATHS = {
  tab: 'M2 3.75a1 1 0 0 1 1-1h10a1 1 0 0 1 1 1v8.5a1 1 0 0 1-1 1H3a1 1 0 0 1-1-1zM2 6.25h12M6.75 2.75v3.5',
  goto: 'M2.75 8h10.5M9.5 4.25 13.25 8 9.5 11.75',
  star: 'M8 1.75l1.9 3.95 4.35.55-3.2 3 .85 4.3L8 11.4l-3.9 2.15.85-4.3-3.2-3 4.35-.55z',
  folder: 'M1.75 4.25a1 1 0 0 1 1-1h3.1l1.5 1.5h5.9a1 1 0 0 1 1 1v6.5a1 1 0 0 1-1 1H2.75a1 1 0 0 1-1-1z',
  folderPlus: 'M1.75 4.25a1 1 0 0 1 1-1h3.1l1.5 1.5h5.9a1 1 0 0 1 1 1v6.5a1 1 0 0 1-1 1H2.75a1 1 0 0 1-1-1zM8 7.25v3.5M6.25 9h3.5',
  clock: 'M8 1.75a6.25 6.25 0 1 1 0 12.5 6.25 6.25 0 0 1 0-12.5zM8 4.75V8l2.25 1.5',
  pencil: 'M11.25 2.25l2.5 2.5-8 8H3.25v-2.5zM9.75 3.75l2.5 2.5',
  share: 'M8 1.75v8.5M5 4.5l3-2.75 3 2.75M3.25 8.5v4.75a1 1 0 0 0 1 1h7.5a1 1 0 0 0 1-1V8.5',
  timer: 'M8 3.75a5.25 5.25 0 1 1 0 10.5 5.25 5.25 0 0 1 0-10.5zM8 6.5V9M6.5 1.75h3',
  keep: 'M4 2.25h8v11.5l-4-2.75-4 2.75z',
  trash: 'M2.75 4.25h10.5M6.25 4.25v-1.5h3.5v1.5M4 4.25l.7 9a1 1 0 0 0 1 .9h4.6a1 1 0 0 0 1-.9l.7-9M6.75 7v4.5M9.25 7v4.5',
  palette: 'M8 1.75a6.25 6.25 0 1 0 0 12.5c.9 0 1.25-.6 1.25-1.25 0-.5-.3-.9-.3-1.4 0-.7.55-1.1 1.2-1.1h1.6a2.5 2.5 0 0 0 2.5-2.5C14.25 4.4 11.45 1.75 8 1.75zM5 7.25h.01M7 4.75h.01M10.25 5h.01',
  plus: 'M8 2.75v10.5M2.75 8h10.5',
  sort: 'M5 13V3M2.5 5.5 5 3l2.5 2.5M11 3v10M8.5 10.5 11 13l2.5-2.5',
  chevronRight: 'M6 3.75 10.25 8 6 12.25',
  chevronDown: 'M3.75 6 8 10.25 12.25 6',
  check: 'M3 8.5l3.25 3.25L13 5',
  close: 'M4.25 4.25l7.5 7.5M11.75 4.25l-7.5 7.5',
  side: 'M4 2.75v5.5a2 2 0 0 0 2 2h7M10.25 7.5 13 10.25 10.25 13',
  settings: 'M2.5 4.75h6M11.5 4.75h2M2.5 11.25h2M7.5 11.25h6M10 3.25v3M6 9.75v3',
  sun: 'M8 5.25a2.75 2.75 0 1 1 0 5.5 2.75 2.75 0 0 1 0-5.5zM8 1.5v1.25M8 13.25v1.25M1.5 8h1.25M13.25 8h1.25M3.4 3.4l.9.9M11.7 11.7l.9.9M3.4 12.6l.9-.9M11.7 4.3l.9-.9',
  chat: 'M2.75 3.25h10.5a1 1 0 0 1 1 1v6a1 1 0 0 1-1 1H7.25l-3 2.25v-2.25h-1.5a1 1 0 0 1-1-1v-6a1 1 0 0 1 1-1z',
  arrowUp: 'M8 13.25V2.75M3.75 7 8 2.75 12.25 7',
  bell: 'M4.25 11.25V7a3.75 3.75 0 0 1 7.5 0v4.25l1 1.25H3.25zM6.75 13.75a1.25 1.25 0 0 0 2.5 0',
  more: 'M3.5 8h.01M8 8h.01M12.5 8h.01',
  calendar: 'M3.25 3.75h9.5a1 1 0 0 1 1 1v8a1 1 0 0 1-1 1h-9.5a1 1 0 0 1-1-1v-8a1 1 0 0 1 1-1zM2.25 6.75h11.5M5.5 2.25v3M10.5 2.25v3',
  memory: 'M8 2.25a4.75 4.75 0 0 0-2.75 8.62v1.88a1 1 0 0 0 1 1h3.5a1 1 0 0 0 1-1v-1.88A4.75 4.75 0 0 0 8 2.25zM6.5 11.75h3M8 5.25v2.5l1.5 1',
} as const

export type IconName = keyof typeof PATHS
</script>

<script setup lang="ts">
const props = withDefaults(defineProps<{ name: IconName; size?: number; filled?: boolean }>(), { size: 16, filled: false })
</script>

<template>
  <svg
    class="kwa-icon"
    viewBox="0 0 16 16"
    :width="props.size"
    :height="props.size"
    :fill="props.filled ? 'currentColor' : 'none'"
    stroke="currentColor"
    stroke-width="1.4"
    stroke-linecap="round"
    stroke-linejoin="round"
    aria-hidden="true"
  ><path :d="PATHS[props.name]" /></svg>
</template>

<style scoped>
.kwa-icon { display: block; flex-shrink: 0; }
</style>
