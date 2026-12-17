<!-- Copyright 2026 Citrix Systems, Inc. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

<script setup lang="ts">
// Asks before the agent may use tools that make changes, naming what it will
// be able to do. Cancel is where focus starts, so a quick Enter doesn't allow
// anything.
import { onMounted, ref } from 'vue'
import { useModalDialog } from '../../composables/useModalDialog'

export interface ChangeGrant {
  label: string
  // What the agent will be able to do, as a phrase: "send and delete email".
  what: string
}

const props = defineProps<{ grants: ChangeGrant[] }>()
const emit = defineEmits<{ (e: 'allow'): void; (e: 'cancel'): void }>()

const box = ref<HTMLElement | null>(null)
const cancel = ref<HTMLButtonElement | null>(null)
useModalDialog(() => box.value, { onClose: () => emit('cancel') })
onMounted(() => cancel.value?.focus())
</script>

<template>
  <div class="ac-scrim">
    <div ref="box" class="ac-box" role="alertdialog" aria-modal="true" aria-labelledby="ac-title" aria-describedby="ac-body">
      <h3 id="ac-title">
        {{ props.grants.length === 1 ? `Allow changes in ${props.grants[0].label}?` : `Allow changes in ${props.grants.length} connectors?` }}
      </h3>
      <div id="ac-body" class="ac-body">
        <p v-if="props.grants.length === 1">
          The agent will be able to {{ props.grants[0].what }} as you, without asking first.
        </p>
        <template v-else>
          <p>The agent will be able to do the following as you, without asking first:</p>
          <ul>
            <li v-for="g in props.grants" :key="g.label"><strong>{{ g.label }}:</strong> {{ g.what }}</li>
          </ul>
        </template>
        <p>This applies to all your chats, to scheduled tasks, and to chats you share.</p>
      </div>
      <div class="ac-foot">
        <button ref="cancel" type="button" class="ac-btn-ghost" @click="emit('cancel')">Cancel</button>
        <button type="button" class="ac-btn" @click="emit('allow')">Allow changes</button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.ac-scrim {
  position: absolute; inset: 0; z-index: 3; border-radius: 12px;
  background: rgba(0, 0, 0, .45);
  display: flex; align-items: center; justify-content: center; padding: 20px;
}
.ac-box {
  width: 440px; max-width: 100%; max-height: 100%; overflow-y: auto;
  background: var(--surface); border: 1px solid var(--border); border-radius: 12px;
  box-shadow: 0 18px 48px rgba(0, 0, 0, .45); padding: 18px 20px 14px;
}
.ac-box h3 { font-size: 15px; font-weight: 700; margin: 0 0 8px; }
.ac-body p { font-size: 13px; line-height: 1.5; color: var(--text); margin: 0 0 8px; }
.ac-body ul { margin: 0 0 10px; padding-left: 18px; font-size: 13px; line-height: 1.5; }
.ac-body li { margin-bottom: 3px; }
.ac-foot { display: flex; justify-content: flex-end; gap: 8px; margin-top: 12px; }
.ac-btn {
  background: var(--orange); color: #fff; border: 1px solid transparent;
  padding: 7px 16px; border-radius: 7px; cursor: pointer; font-size: 13px; font-weight: 600;
}
.ac-btn:hover { filter: brightness(.95); }
.ac-btn-ghost {
  background: var(--surface); border: 1px solid var(--border); color: var(--text);
  padding: 7px 14px; border-radius: 7px; cursor: pointer; font-size: 13px;
}
.ac-btn-ghost:hover { background: var(--surface3); }
.ac-btn:focus-visible, .ac-btn-ghost:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
</style>
