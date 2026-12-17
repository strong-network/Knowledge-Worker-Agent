<!-- Copyright 2026 Citrix Systems, Inc. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

<script setup lang="ts">
// A reminder the agent added in this chat, under the turn that added it:
// what and when, with Undo. The agent confirms it in its reply too. While
// Outlook Calendar is connected, it also asks whether the reminder goes to
// Outlook, unless the setting answers that: KWA, not the agent, handles the
// answer.
import { computed, ref } from 'vue'
import type { Reminder } from '../../api'
import { useRemindersStore } from '../../stores/reminders'
import Icon from '../Icon.vue'

const props = defineProps<{ reminder: Reminder }>()
const reminders = useRemindersStore()

const label = computed(() => {
  switch (props.reminder.state) {
    case 'cancelled': return 'Reminder removed:'
    case 'done': return 'Reminder done:'
    default: return 'Reminder set:'
  }
})
const removed = computed(() => props.reminder.state === 'cancelled')

const open = computed(() => ['pending', 'due', 'snoozed'].includes(props.reminder.state))
const added = computed(() => reminders.outlook.available && props.reminder.outlook === 'add' && props.reminder.state !== 'cancelled')
const ask = computed(() =>
  reminders.outlook.available && open.value && !props.reminder.outlook && reminders.outlook.setting !== 'never')
// The first time, the question offers to answer it for good.
const firstTime = computed(() => reminders.outlook.setting === '')
const busy = ref(false)
async function answer(add: boolean, setting?: 'always' | 'ask' | 'never') {
  if (busy.value) return
  busy.value = true
  try {
    await reminders.answerOutlook(props.reminder, add, setting)
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="reminder-set" :class="{ removed }" role="status">
    <Icon name="bell" :size="15" class="rs-icon" />
    <span class="rs-text">
      <strong>{{ label }}</strong> <em>{{ reminder.text }}</em>
      <template v-if="reminder.when && reminder.state !== 'done'"> · {{ reminder.when }}</template>
    </span>
    <button
      v-if="reminder.state !== 'done'"
      type="button"
      class="rs-btn"
      @click="removed ? reminders.change(reminder, 'restore') : reminders.change(reminder, 'cancel')"
    >{{ removed ? 'Add it back' : 'Undo' }}</button>
    <div v-if="ask" class="rs-outlook" role="group" aria-label="Outlook">
      <Icon name="calendar" :size="15" class="rs-cal" />
      <template v-if="firstTime">
        <span class="rs-q">Also add your reminders to your Outlook calendar?</span>
        <button type="button" class="rs-btn" :disabled="busy" @click="answer(true, 'always')">Always</button>
        <button type="button" class="rs-btn" :disabled="busy" @click="answer(true, 'ask')">Just this one</button>
        <button type="button" class="rs-btn" :disabled="busy" @click="answer(false, 'ask')">Not this one</button>
        <button type="button" class="rs-btn" :disabled="busy" @click="answer(false, 'never')">Never</button>
      </template>
      <template v-else>
        <button type="button" class="rs-btn" :disabled="busy" @click="answer(true)">{{ busy ? 'Adding…' : 'Add to Outlook' }}</button>
        <button type="button" class="rs-btn" :disabled="busy" @click="answer(false)">Not this one</button>
      </template>
    </div>
    <div v-else-if="added" class="rs-outlook" role="status">
      <Icon name="calendar" :size="15" class="rs-cal" />
      <template v-if="reminder.outlook_error">
        <span class="rs-q">Couldn't add it to Outlook. {{ reminder.outlook_error }}</span>
        <button v-if="open" type="button" class="rs-btn" :disabled="busy" @click="answer(true)">Try again</button>
      </template>
      <span v-else class="rs-q">Added to Outlook</span>
    </div>
  </div>
</template>

<style scoped>
.reminder-set {
  display: flex; flex-wrap: wrap; align-items: center; gap: 10px;
  max-width: 812px; margin: 4px auto 14px; padding: 9px 14px;
  border: 1px solid var(--border); border-radius: 10px; background: var(--surface2);
  font-size: 13.5px; color: var(--text);
}
.reminder-set.removed { color: var(--text2); }
.rs-icon { color: var(--attention); }
.rs-text { flex: 1; min-width: 0; }
.rs-text em { font-style: normal; }
.rs-btn {
  flex-shrink: 0; padding: 4px 10px; border: 1px solid var(--border); border-radius: 7px;
  background: var(--surface); color: var(--text); font: inherit; font-size: 13px; cursor: pointer;
}
.rs-btn:hover { background: var(--hover); }
.rs-btn:disabled { opacity: 0.6; cursor: default; }
.rs-outlook {
  flex-basis: 100%; display: flex; flex-wrap: wrap; align-items: center; gap: 8px;
  padding-top: 8px; border-top: 1px solid var(--border); color: var(--text2);
}
.rs-cal { color: var(--text2); }
.rs-q { margin-right: 4px; }
.rs-btn:focus-visible { outline: 2px solid var(--accent); outline-offset: 2px; }
</style>
