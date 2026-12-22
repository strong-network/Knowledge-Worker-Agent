<!-- Copyright 2026 Citrix Systems, Inc. -->
<!-- SPDX-License-Identifier: Apache-2.0 -->

<script setup lang="ts">
import { ref, watch, onMounted, onBeforeUnmount } from 'vue'
import { useUiStore } from './stores/ui'
import { useSessionsStore } from './stores/sessions'
import { useUploadsStore } from './stores/uploads'
import { useChatStore } from './stores/chat'
import { useProvidersStore } from './stores/providers'
import { useShareStore } from './stores/share'
import { useOnboardingStore } from './stores/onboarding'
import { useFoldersStore } from './stores/folders'
import { useTabsStore } from './stores/tabs'
import { useStatusStore } from './stores/status'
import { useTodayStore } from './stores/today'
import { useRemindersStore } from './stores/reminders'
import { useMemoryStore } from './stores/memory'
import {
  BACKEND_UNAVAILABLE_EVENT, BackendUnavailableError, checkBackendReady, fetchActiveStreams, fetchApiAuthSession,
  type ApiAuthSession,
} from './api'
import MigrationBanner from './components/MigrationBanner.vue'
import DiskSpaceBanner from './components/DiskSpaceBanner.vue'
import WorkspaceUpdateBanner from './components/WorkspaceUpdateBanner.vue'
import { useActivityMonitor } from './composables/useActivityMonitor'
import { startAnalytics } from './analytics'
import AppSidebar from './components/sidebar/AppSidebar.vue'
import ChatView from './components/chat/ChatView.vue'
import ProjectView from './components/chat/ProjectView.vue'
import ScheduledTasksView from './components/scheduled/ScheduledTasksView.vue'
import ArtifactsView from './components/artifacts/ArtifactsView.vue'
import SearchView from './components/search/SearchView.vue'
import TabStrip from './components/TabStrip.vue'
import TodayPage from './components/today/TodayPage.vue'
import ModalHost from './components/modals/ModalHost.vue'
import ToastNotification from './components/ToastNotification.vue'
import LoadingPage from './components/LoadingPage.vue'
import BackendDownPage from './components/BackendDownPage.vue'
import ApiAuthPage from './components/ApiAuthPage.vue'
import BackendDisconnectedPopup from './components/BackendDisconnectedPopup.vue'

const ui = useUiStore()
const sessionsStore = useSessionsStore()
const uploads = useUploadsStore()
const chatStore = useChatStore()
const providers = useProvidersStore()

// Report typing/click activity as platform ACTIVE/IDLE heartbeats.
// Registers its own mount/unmount lifecycle hooks.
useActivityMonitor()

let dragDepth = 0
let backendHealthHandle: number | undefined
const backendDown = ref(false)
const backendDownError = ref('')
const backendStarting = ref(false)
const loading = ref(true)
const apiAuthNeeded = ref(false)
const backendDisconnected = ref(false)
const backendDisconnectedError = ref('')
const appBootstrapped = ref(false)

const RETRY_MS = 1000
// How long the server may go unanswered, at first load, before the page says so.
const UNREACHABLE_GRACE_MS = 15000
let confirmingDisconnect = false

const sleep = (ms: number) => new Promise<void>(resolve => window.setTimeout(resolve, ms))

function hasFiles(e: DragEvent): boolean {
  const types = e.dataTransfer?.types
  if (!types) return false
  for (let i = 0; i < types.length; i++) {
    if (types[i] === 'Files') return true
  }
  return false
}

function onWindowDragEnter(e: DragEvent) {
  if (!hasFiles(e)) return
  e.preventDefault()
  dragDepth++
  uploads.dragOver = true
}

function onWindowDragOver(e: DragEvent) {
  if (!hasFiles(e)) return
  e.preventDefault()
  if (e.dataTransfer) e.dataTransfer.dropEffect = 'copy'
}

function onWindowDragLeave(e: DragEvent) {
  if (!hasFiles(e)) return
  dragDepth = Math.max(0, dragDepth - 1)
  if (dragDepth === 0) uploads.dragOver = false
}

async function onWindowDrop(e: DragEvent) {
  if (!hasFiles(e)) return
  e.preventDefault()
  dragDepth = 0
  uploads.dragOver = false
  if (e.dataTransfer?.files && e.dataTransfer.files.length > 0) {
    await uploads.handleFiles(Array.from(e.dataTransfer.files))
  }
}

async function checkBackend(): Promise<boolean> {
  try {
    await checkBackendReady()
    backendDownError.value = ''
    return true
  } catch (err) {
    backendDownError.value = err instanceof Error && err.message
      ? err.message
      : 'Backend is not reachable'
    return false
  }
}

function stopBackendHealthMonitor() {
  if (backendHealthHandle) {
    window.clearInterval(backendHealthHandle)
    backendHealthHandle = undefined
  }
}

function showBackendDown(err?: unknown) {
  if (err instanceof Error && err.message) {
    backendDownError.value = err.message
  } else if (typeof err === 'string' && err) {
    backendDownError.value = err
  }
  backendStarting.value = false
  backendDown.value = true
  providers.stop()
  stopBackendHealthMonitor()
}

function showBackendDisconnected(err?: unknown) {
  if (err instanceof Error && err.message) {
    backendDisconnectedError.value = err.message
  } else if (typeof err === 'string' && err) {
    backendDisconnectedError.value = err
  }
  backendDisconnected.value = true
  providers.stop()
  stopBackendHealthMonitor()
}

// One failed request can be a passing network or proxy error, so the server is
// asked once more before the app says it's disconnected.
async function confirmDisconnected() {
  if (confirmingDisconnect || backendDisconnected.value) return
  confirmingDisconnect = true
  try {
    await sleep(2000)
    if (!(await checkBackend())) showBackendDisconnected(backendDownError.value)
  } finally {
    confirmingDisconnect = false
  }
}

// While the app loads, bootstrapApp decides what a failure means: a background
// request that fails then, such as the provider list, is tried again later.
function onBackendUnavailable() {
  if (appBootstrapped.value) void confirmDisconnected()
}

// Waits until the server is ready and answers whether it needs a sign-in.
// A server that is still starting is waited for; one that doesn't answer, or
// can't start, is given a short while. Returns null when it gave up.
async function waitForBackend(): Promise<ApiAuthSession | null> {
  let failingSince = 0
  for (;;) {
    try {
      await checkBackendReady()
      const auth = await fetchApiAuthSession()
      backendStarting.value = false
      return auth
    } catch (err) {
      if (err instanceof BackendUnavailableError && err.status === 'starting') {
        failingSince = 0
      } else {
        failingSince ||= Date.now()
        if (Date.now() - failingSince >= UNREACHABLE_GRACE_MS) {
          showBackendDown(err)
          return null
        }
      }
      backendStarting.value = true
    }
    await sleep(RETRY_MS)
  }
}

function startBackendHealthMonitor() {
  if (backendHealthHandle) return
  backendHealthHandle = window.setInterval(async () => {
    if (!confirmingDisconnect) await checkBackend()
  }, 5000)
}

async function onApiAuthenticated() {
  apiAuthNeeded.value = false
  await loadApp()
}

async function bootstrapApp() {
  ui.initTheme()
  const auth = await waitForBackend()
  if (!auth) return
  if (auth.required && !auth.authenticated) {
    apiAuthNeeded.value = true
    return
  }

  providers.start()
  await sessionsStore.loadModels()
  // A sign-in, a sign-out or a key changes which models can run, wherever it
  // happened, and the server's presets change once it has listed them.
  watch(
    () => [providers.usable.map((p) => p.id).join(','), JSON.stringify(providers.presets), providers.serverDefault].join('|'),
    () => void sessionsStore.loadModels(),
  )
  await sessionsStore.loadAgents()
  // Together, so no chat shows in Recent before its folder is known.
  await Promise.all([sessionsStore.loadSessions(), useFoldersStore().load()])
  // Not awaited: a badge must never hold up the first paint, and a failure
  // here should cost nothing but the badge.
  void ui.refreshTidyCount()
  // This window's tabs come back, or the last saved set. A new window shows
  // Today; a reload shows what it showed, and with no chat tab left, the most
  // recent chat opens, or a new one.
  const { chat: restored, today } = useTabsStore().start()
  try {
    if (restored) {
      await sessionsStore.switchSession(restored)
    } else if (today) {
      // Today needs no open chat.
    } else if (sessionsStore.sessions.length > 0 && !sessionsStore.currentSessionId) {
      await sessionsStore.switchSession(sessionsStore.sessions[0].id)
    } else if (sessionsStore.sessions.length === 0) {
      await sessionsStore.createSession({ name: 'New Chat' })
    }
  } catch (err) {
    // One chat that doesn't open is no reason to hold back the whole app.
    console.error('[App] Failed to open a chat:', err)
    ;(window as any).showToast?.('Couldn\'t open the chat. Select it again or start a new one.')
  }
  loading.value = false
  // Markers for every chat's state, on the tabs and in the chat list, and
  // what Today shows.
  useStatusStore().start()
  useRemindersStore().start()
  void useMemoryStore().load()
  useTodayStore().start()

  // Re-attach to any sessions whose work is still running on the
  // server (survives page reload). The dispatcher kept the process alive
  // and buffered all events; replay+live-stream them now.
  try {
    const active = await fetchActiveStreams()
    for (const sid of active) {
      if (!chatStore.isStreamingSession(sid)) {
        chatStore.attachStream(sid)
      }
    }
  } catch (err) {
    console.warn('[App] Failed to fetch active streams:', err)
  }
  // Keep the open chat live: turns started by anyone else — a guest, another
  // tab, the queue — arrive on its /events connection.
  watch(() => sessionsStore.currentSessionId, (id) => chatStore.followSession(id), { immediate: true })
  // Shared chats the owner does not have open still need watching.
  useShareStore().start()

  window.addEventListener('dragenter', onWindowDragEnter)
  window.addEventListener('dragover', onWindowDragOver)
  window.addEventListener('dragleave', onWindowDragLeave)
  window.addEventListener('drop', onWindowDrop)
  appBootstrapped.value = true
  startBackendHealthMonitor()
  // The setup guide or what's new, if either has something to say.
  void useOnboardingStore().check()
  // Usage analytics, if the server has it on. Never in the other windows.
  void startAnalytics(() => ui.activeModal || ui.activeView)
}

async function loadApp() {
  loading.value = true
  try {
    await bootstrapApp()
  } catch (err) {
    console.error('[App] Initialization failed:', err)
    // Only a server that really doesn't answer is reported as down: that page
    // reloads once the server is ready, which would repeat any other error.
    if (!(await checkBackend())) showBackendDown(backendDownError.value)
    else (window as any).showToast?.('Something didn\'t load. Reload the page to try again.')
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  window.addEventListener(BACKEND_UNAVAILABLE_EVENT, onBackendUnavailable)
  void loadApp()
})

onBeforeUnmount(() => {
  stopBackendHealthMonitor()
  window.removeEventListener(BACKEND_UNAVAILABLE_EVENT, onBackendUnavailable)
  window.removeEventListener('dragenter', onWindowDragEnter)
  window.removeEventListener('dragover', onWindowDragOver)
  window.removeEventListener('dragleave', onWindowDragLeave)
  window.removeEventListener('drop', onWindowDrop)
})
</script>

<template>
  <Transition name="loading">
    <LoadingPage v-if="loading" :starting="backendStarting" />
  </Transition>
  <BackendDownPage v-if="backendDown" :initial-error="backendDownError" />
  <ApiAuthPage v-else-if="apiAuthNeeded" @authenticated="onApiAuthenticated" />
  <template v-else-if="!backendStarting">
    <AppSidebar />
    <div id="sidebar-overlay" :class="{ show: ui.sidebarOpen }" @click="ui.closeSidebar()" />
    <main id="main">
      <TabStrip v-if="appBootstrapped" />
      <MigrationBanner />
      <DiskSpaceBanner />
      <WorkspaceUpdateBanner />
      <TodayPage v-if="ui.activeView === 'today'" />
      <ProjectView v-else-if="ui.activeView === 'project'" />
      <ScheduledTasksView v-else-if="ui.activeView === 'scheduled'" />
      <ArtifactsView v-else-if="ui.activeView === 'artifacts'" />
      <SearchView v-else-if="ui.activeView === 'search'" />
      <ChatView v-else />
    </main>
    <ModalHost />
    <ToastNotification />
    <BackendDisconnectedPopup v-if="backendDisconnected" :error="backendDisconnectedError" />
    <div v-if="uploads.dragOver" id="global-drop-overlay">
      <div class="drop-card">
        <div class="drop-icon">📎</div>
        <div class="drop-title">Drop files to attach</div>
        <div class="drop-sub">They will be uploaded to the current chat</div>
      </div>
    </div>
  </template>
</template>

<style scoped>
.loading-leave-active { transition: opacity .25s ease; pointer-events: none; }
.loading-leave-to { opacity: 0; }
@media (prefers-reduced-motion: reduce) {
  .loading-leave-active { transition: none; }
}

#main {
  flex: 1;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  min-width: 0;
}

/* With no sidebar beside it, a top row starts under the window buttons on the
   left when the title bar is hidden. */
@media (max-width: 768px) {
  #main { --header-inset-left: var(--titlebar-left); }
}

#sidebar-overlay {
  display: none;
  position: fixed;
  inset: 0;
  z-index: 299;
  background: rgba(0, 0, 0, .45);
  backdrop-filter: blur(2px);
}
#sidebar-overlay.show { display: block; }

#global-drop-overlay {
  position: fixed;
  inset: 0;
  z-index: 9999;
  background: rgba(3, 169, 241, 0.10);
  border: 3px dashed var(--accent);
  display: flex;
  align-items: center;
  justify-content: center;
  pointer-events: none;
  backdrop-filter: blur(2px);
}
.drop-card {
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: 14px;
  padding: 28px 40px;
  text-align: center;
  box-shadow: 0 10px 40px rgba(0,0,0,.25);
}
.drop-icon { font-size: 42px; margin-bottom: 8px; }
.drop-title { font-size: 18px; font-weight: 600; color: var(--text); }
.drop-sub { font-size: 13px; color: var(--text2); margin-top: 4px; }

@media (max-width: 768px) {
  #main { margin-left: 0; }
}
</style>
