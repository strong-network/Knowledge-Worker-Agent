// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

export interface SessionConfig {
  backend?: 'opencode'
  model?: string
  mode?: string
  workspace?: string
  workdir?: string
  system_prompt?: string
  context_files?: string[]
  permissions?: Record<string, boolean>
  yolo?: boolean
  agent?: string
  temporary?: boolean
}

export interface AgentInfo {
  // id is the opencode-resolvable agent identifier (file stem); this is what
  // must be sent as config.agent. name is the human-friendly display label.
  id: string
  name: string
  description: string
  filename: string
  // Which tier the agent came from: 'assigned' means the central config repo
  // gave it to this workspace, 'personal' means it lives in the user's own
  // OpenCode config. Pickers group on this so an agent nobody assigned cannot
  // pass for one IT did. Older servers omit it, so treat it as optional.
  source?: 'assigned' | 'personal'
}

// SavedPrompt is a user-owned starter chip. agentKind is the friendly
// selector choice ('default' | 'thinking' | 'custom'); agentId is the custom
// agent's opencode id when agentKind === 'custom' (empty otherwise). There is
// no raw model field — the model comes from the chosen agent/preset.
export interface SavedPrompt {
  id: string
  name: string
  prompt: string
  agentKind: 'default' | 'thinking' | 'custom'
  agentId: string
  position: number
}

interface SavedPromptWire {
  id: string
  name: string
  prompt: string
  agent_kind: string
  agent_id: string
  position: number
}

function fromWireSavedPrompt(w: SavedPromptWire): SavedPrompt {
  const kind = w.agent_kind === 'thinking' || w.agent_kind === 'custom' ? w.agent_kind : 'default'
  return {
    id: w.id,
    name: w.name,
    prompt: w.prompt,
    agentKind: kind,
    agentId: w.agent_id || '',
    position: w.position ?? 0,
  }
}

export interface Session {
  id: string
  name: string
  model: string
  mode: string
  workspace: string
  backend: 'opencode'
  agent?: string
  created_at: string
  updated_at: string
  pinned?: boolean
  favorite?: boolean
  draft?: string
  config?: SessionConfig
  // Number of messages in the session (populated by list endpoints).
  messages?: number
  // Projects: the project this chat belongs to ('' for loose chats) and the
  // project-scoped star flag (distinct from the global `favorite`).
  project_id?: string
  project_starred?: boolean
  // Scheduled tasks: the scheduled task this chat was created by ('' for normal chats).
  // Populated by list endpoints; used to exclude task runs from Recent.
  task_id?: string
  // Cross-session retrieval: how many day notes summarise this chat. Notes survive deletion by
  // default, so the delete confirmation uses this to say what is at stake
  // instead of asking abstractly. 0 unless day notes are enabled.
  note_count?: number
  // deprecated marks a legacy GitHub Copilot session. Such sessions are
  // read-only: the composer is disabled and the chat endpoint rejects turns.
  deprecated?: boolean
  // Chat sharing: shared now, how many people have opened it, and how many are here.
  shared?: boolean
  guest_count?: number
  present?: number
  // Temporary chats: deleted 24 hours after the last message. expires_at is
  // when, on this browser's clock (ms), from the server's time left.
  temporary?: boolean
  expires_at?: number
  // Side chats: the chat this one was started from ('' for other chats).
  parent_id?: string
  // Chat folders: the user's own folder the chat is in ('' for Starred or
  // Recent), and its last message (RFC 3339), which the chat list sorts by.
  folder_id?: string
  activity_at?: string
}

/**
 * Per-turn token/cost report. Produced by the backend `usage` SSE frame and
 * also stored on the assistant message, so a reloaded conversation can show
 * the same figures the live stream showed.
 */
export interface UsageInfo {
  tokens_in?: number
  tokens_in_reported?: boolean
  tokens_out?: number
  cost?: number
  premium_reqs?: number
  tool_calls?: number
  files_modified?: number
  lines_added?: number
  lines_removed?: number
}

export interface Message {
  // The stored message's id; absent until the history is reloaded.
  id?: number
  role: 'user' | 'assistant'
  content: string
  // RFC3339 UTC, from the server (backend: created_at). Absent on messages
  // recorded before the server started returning it.
  createdAt?: string
  usage?: UsageInfo
  // A guest who wrote a user message. Absent means the owner.
  authorId?: string
  authorName?: string
  // The chat turn that wrote the message; the same id is on the turn's live
  // frames, so a turn already shown is recognised. Absent on older rows.
  turnId?: string
  toolCalls?: Array<{
    name: string
    callId: string
    args?: string
    status: 'running' | 'done' | 'error' | 'blocked'
    output?: string
  }>
}

export interface HistoryResponse {
  messages: Message[]
}

function toBackendSessionConfig(config: SessionConfig & { name?: string }): Record<string, unknown> {
  const payload: Record<string, unknown> = { ...config }
  if (config.name) {
    payload.label = config.name
    delete payload.name
  }
  if (config.workspace) {
    payload.workdir = config.workspace
    delete payload.workspace
  }
  return payload
}

export interface FileEntry {
  name: string
  path: string
  is_dir: boolean
  size: number
  mod_time: string
}

export interface FileViewResponse {
  name: string
  path: string
  type: 'text' | 'binary' | 'image'
  content: string
  size: number
  mime?: string
}

export interface ModelStats {
  summary: {
    total_sessions: number
    active_sessions: number
    total_requests: number
    total_tool_calls: number
    avg_tool_calls_per_session: number
    avg_tool_calls_per_active_session: number
    avg_tool_calls_per_request: number
  }
  models: Array<{
    model: string
    requests: number
    premium_reqs: number
    tokens_in: number
    tokens_out: number
    total_input: number
    total_output: number
    tool_calls: number
    files_modified: number
    lines_added: number
    lines_removed: number
    cost: number
    count: number
  }>
  daily_cost?: Array<{
    day: string
    cost: number
    requests: number
  }>
}

// ── API Client ──

const BASE = ''
export const BACKEND_UNAVAILABLE_EVENT = 'kwa-backend-unavailable'

// A database an older version left at the old place since the files moved
// into one folder.
export interface MigrationInfo {
  state: 'stray' | string
  path?: string
}

// Present while less than 5% of the workspace's disk is free.
export interface LowDiskInfo {
  free: string
  total: string
  percent_free: number
  workspace?: string
  console_url?: string
}

export interface BackendStatus {
  status: 'starting' | 'ready' | 'degraded' | 'blocked' | string
  opencode_ready: boolean
  migration?: MigrationInfo
  disk?: LowDiskInfo
}

export class BackendUnavailableError extends Error {
  readonly backendUnavailable = true

  // status is what the server reported, when it answered but isn't ready.
  constructor(message: string, readonly status = '') {
    super(message)
    this.name = 'BackendUnavailableError'
  }
}

export function isBackendUnavailableError(err: unknown): err is BackendUnavailableError {
  return err instanceof BackendUnavailableError ||
    (typeof err === 'object' && err !== null && (err as { backendUnavailable?: boolean }).backendUnavailable === true)
}

export function notifyBackendUnavailable(message: string) {
  if (typeof window === 'undefined') return
  window.dispatchEvent(new CustomEvent(BACKEND_UNAVAILABLE_EVENT, {
    detail: { message },
  }))
}

function backendUnavailable(message: string, status = ''): BackendUnavailableError {
  const err = new BackendUnavailableError(message, status)
  notifyBackendUnavailable(message)
  return err
}

function isBackendDownStatus(status: number): boolean {
  return status === 0 || status === 404 || status === 502 || status === 503 || status === 504
}

function errorMessage(err: unknown, fallback: string): string {
  return err instanceof Error && err.message ? err.message : fallback
}

async function readJSONResponse<T>(res: Response, label: string): Promise<T> {
  const contentType = res.headers.get('content-type') || ''
  if (!contentType.includes('application/json')) {
    throw backendUnavailable(`${label} did not return backend JSON`)
  }
  return res.json() as Promise<T>
}

export async function fetchBackendStatus(): Promise<BackendStatus> {
  let res: Response
  try {
    res = await fetch(`${BASE}/api/status?t=${Date.now()}`, { cache: 'no-store' })
  } catch (err) {
    throw backendUnavailable(errorMessage(err, 'Backend is not reachable'))
  }
  if (!res.ok) {
    throw backendUnavailable(`Backend status check returned ${res.status}`)
  }
  const status = await readJSONResponse<BackendStatus>(res, 'Backend status check')
  if (!status || typeof status.status !== 'string' || typeof status.opencode_ready !== 'boolean') {
    throw backendUnavailable('Backend status check returned an unexpected response')
  }
  return status
}

export interface ApiAuthSession {
  required: boolean
  authenticated: boolean
}

export async function fetchApiAuthSession(): Promise<ApiAuthSession> {
  const res = await fetch(`${BASE}/api/auth/session?t=${Date.now()}`, { cache: 'no-store' })
  if (!res.ok) {
    throw backendUnavailable(`Auth session check returned ${res.status}`)
  }
  return readJSONResponse<ApiAuthSession>(res, 'Auth session check')
}

export async function loginApiSession(token: string): Promise<void> {
  const res = await fetch(`${BASE}/api/auth/session`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ token }),
  })
  if (!res.ok) {
    let msg = `Sign-in failed (${res.status})`
    try {
      const data = await res.json()
      if (data && typeof data.error === 'string' && data.error) msg = data.error
    } catch {
      /* ignore non-JSON error body */
    }
    throw new Error(msg)
  }
}

export async function checkBackendReady(): Promise<BackendStatus> {
  const status = await fetchBackendStatus()
  if (status.status === 'blocked') {
    // Every page then says why the server can't start.
    window.location.reload()
  }
  if (status.status !== 'ready' || !status.opencode_ready) {
    throw backendUnavailable(`Backend is ${status.status || 'not ready'}`, status.status)
  }
  return status
}

// Tells the server someone is using the UI, so the workspace is not paused
// while the user reads or types between chat turns. Best-effort: the request
// carries no payload and a failure is never surfaced.
export function reportActivity(): void {
  fetch(`${BASE}/api/activity`, { method: 'POST', keepalive: true }).catch(() => {
    /* keep-alive is best-effort; never disrupt the app */
  })
}

export async function fetchSessions(): Promise<Session[]> {
  const res = await fetch(`${BASE}/api/sessions`)
  if (!res.ok) throw new Error(`Failed to fetch sessions: ${res.statusText}`)
  const data = await res.json()
  return data.map((s: any) => ({
    id: s.session_id || s.id,
    name: s.label || s.name || '',
    model: s.model || '',
    mode: s.mode || '',
    workspace: s.workdir || s.workspace || '',
    backend: 'opencode',
    agent: s.agent || '',
    created_at: s.created_at || '',
    updated_at: s.updated_at || '',
    pinned: s.pinned || false,
    favorite: s.favorite || false,
    draft: typeof s.draft === 'string' ? s.draft : '',
    messages: s.messages || 0,
    deprecated: s.deprecated === true,
    project_id: s.project_id || '',
    project_starred: s.project_starred === true,
    task_id: s.task_id || '',
    note_count: s.note_count || 0,
    shared: s.shared === true,
    guest_count: s.guest_count || 0,
    present: s.present || 0,
    temporary: s.temporary === true,
    expires_at: s.temporary === true ? Date.now() + (s.expires_in || 0) * 1000 : undefined,
    parent_id: s.parent_id || '',
    folder_id: s.folder_id || '',
    activity_at: s.activity_at || s.updated_at || '',
  }))
}

export async function createSession(config: SessionConfig & { name?: string }): Promise<Session> {
  const payload = toBackendSessionConfig(config)

  const res = await fetch(`${BASE}/api/sessions/new`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  })
  if (!res.ok) throw new Error(`Failed to create session: ${res.statusText}`)
  return createdSession(await res.json(), config)
}

/** Starts a side chat of a chat: a temporary chat that knows its conversation. */
export async function createSideChat(parentId: string): Promise<Session> {
  const res = await fetch(`${BASE}/api/sessions/${encodeURIComponent(parentId)}/side`, { method: 'POST' })
  const data = await res.json().catch(() => ({}))
  if (!res.ok) throw new SessionError(res.status, data.error || res.statusText)
  return createdSession(data)
}

// The server answers a new chat with { session_id, config }.
function createdSession(data: any, config: SessionConfig & { name?: string } = {}): Session {
  return {
    id: data.session_id,
    name: data.config?.label || config.name || '',
    model: data.config?.model || config.model || '',
    mode: data.config?.mode || config.mode || '',
    workspace: data.config?.workdir || config.workspace || '',
    backend: 'opencode',
    agent: data.config?.agent || config.agent || '',
    created_at: new Date().toISOString(),
    updated_at: new Date().toISOString(),
    pinned: false,
    favorite: false,
    temporary: data.config?.temporary === true,
    expires_at: data.config?.temporary === true ? Date.now() + TEMPORARY_MS : undefined,
    parent_id: data.config?.parent_id || '',
  }
}

export const TEMPORARY_MS = 24 * 60 * 60 * 1000

export interface TemporaryState {
  temporary: boolean
  expires_in: number
  favorite: boolean
  pinned: boolean
}

// The chat was a temporary chat, deleted after 24 hours without a message.
export class ChatGoneError extends Error {}

// A refusal from the server, with its reason for the user.
export class SessionError extends Error {
  constructor(public status: number, message: string) {
    super(message)
  }
}

/** Makes a chat temporary, or keeps it (saves it to the history again). */
export async function setSessionTemporary(id: string, temporary: boolean): Promise<TemporaryState> {
  const res = await fetch(`${BASE}/api/sessions/${encodeURIComponent(id)}/temporary`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ temporary }),
  })
  const data = await res.json().catch(() => ({}))
  if (!res.ok) throw new SessionError(res.status, data.error || res.statusText)
  return data
}

// Chat folders: the user's own folders in the chat list. A chat is in Starred,
// one of these, or Recent.
export type FolderColor = 'teal' | 'purple' | 'magenta' | 'brown' | 'slate' | 'grey'
export const FOLDER_COLORS: FolderColor[] = ['teal', 'purple', 'magenta', 'brown', 'slate', 'grey']

export interface ChatFolder {
  id: string
  name: string
  color: FolderColor
  created_at: string
}

/** Where a chat can be moved: Starred, a folder's ID, or '' for Recent. */
export type FolderTarget = 'starred' | string

async function folderRequest<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(`${BASE}${path}`, {
    method,
    headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  const data = await res.json().catch(() => ({}))
  if (!res.ok) throw new SessionError(res.status, data.error || res.statusText)
  return data as T
}

export async function fetchFolders(): Promise<ChatFolder[]> {
  const data = await folderRequest<{ folders?: ChatFolder[] }>('GET', '/api/folders')
  return Array.isArray(data.folders) ? data.folders : []
}

export function createFolder(name: string, color: FolderColor): Promise<ChatFolder> {
  return folderRequest('POST', '/api/folders', { name, color })
}

export function updateFolder(id: string, change: { name?: string; color?: FolderColor }): Promise<ChatFolder> {
  return folderRequest('PATCH', `/api/folders/${encodeURIComponent(id)}`, change)
}

export function deleteFolder(id: string): Promise<{ moved: number }> {
  return folderRequest('DELETE', `/api/folders/${encodeURIComponent(id)}`)
}

export async function moveChat(sessionId: string, folder: FolderTarget): Promise<void> {
  await folderRequest('PUT', `/api/sessions/${encodeURIComponent(sessionId)}/folder`, { folder })
}

/** A chat's state for the chat list and the tabs. */
export interface ChatActivity {
  session_id: string
  // Last activity in unix seconds; absent when it's before `since`.
  activity_at?: number
  // With activity_at: the assistant has replied in the chat.
  replied?: boolean
  running: boolean
  waiting: boolean
  // What a waiting chat waits for: the agent's first question, or the
  // connector to sign in to.
  question?: string
  sign_in?: string
}

/** Chats with activity since `since` (unix seconds), and every running or waiting turn. */
export async function fetchChatActivity(since: number): Promise<{ now: number; sessions: ChatActivity[] }> {
  const data = await folderRequest<{ now?: number; sessions?: ChatActivity[] }>(
    'GET', `/api/sessions/activity${since ? `?since=${since}` : ''}`,
  )
  return { now: data.now ?? 0, sessions: Array.isArray(data.sessions) ? data.sessions : [] }
}

/**
 * Deletes a chat.
 *
 * Cross-session retrieval: day notes describing the chat are KEPT by default, so routine cleanup
 * does not erase the record of what was worked on. Pass deleteNotes to remove
 * them in the same action -- the consent path for deleting a chat *because of
 * what is in it*, where a surviving summary would defeat the deletion.
 */
export async function deleteSession(id: string, deleteNotes = false, forgetMemory = false): Promise<void> {
  const params = new URLSearchParams()
  if (deleteNotes) params.set('notes', 'delete')
  if (forgetMemory) params.set('memory', 'forget')
  const q = params.toString() ? `?${params}` : ''
  const res = await fetch(`${BASE}/api/sessions/${id}${q}`, { method: 'DELETE' })
  if (!res.ok) throw new Error(`Failed to delete session: ${res.statusText}`)
}

// auto marks a rename made on the user's behalf (the placeholder derived from
// the first prompt). A deliberate rename — one the user typed — leaves it unset,
// which tells the server never to overwrite the name with a generated title.
export async function renameSession(id: string, name: string, auto = false): Promise<void> {
  const res = await fetch(`${BASE}/api/sessions/${id}/rename`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(auto ? { name, auto: true } : { name }),
  })
  if (!res.ok) throw new Error(`Failed to rename session: ${res.statusText}`)
}

export async function pinSession(id: string, pinned: boolean): Promise<void> {
  const res = await fetch(`${BASE}/api/sessions/${id}/pin`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ pinned }),
  })
  if (!res.ok) throw new Error(`Failed to pin session: ${res.statusText}`)
}

export async function favoriteSession(id: string, favorite: boolean): Promise<void> {
  const res = await fetch(`${BASE}/api/sessions/${id}/favorite`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ favorite }),
  })
  if (!res.ok) throw new Error(`Failed to favorite session: ${res.statusText}`)
}

export async function getSessionDraft(sessionId: string): Promise<string> {
  const res = await fetch(`${BASE}/api/sessions/${sessionId}/draft`)
  if (!res.ok) throw new Error(`Failed to fetch draft: ${res.statusText}`)
  const data = await res.json()
  return typeof data?.draft === 'string' ? data.draft : ''
}

export async function saveSessionDraft(sessionId: string, draft: string): Promise<void> {
  const res = await fetch(`${BASE}/api/sessions/${sessionId}/draft`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ draft }),
  })
  if (!res.ok) throw new Error(`Failed to save draft: ${res.statusText}`)
}

// Per-chat MCP connector selection.
export interface SessionConnector {
  name: string
  selected: boolean
  status: string
}

export async function getSessionMcp(sessionId: string): Promise<SessionConnector[]> {
  const res = await fetch(`${BASE}/api/sessions/${sessionId}/mcp`)
  if (!res.ok) throw new Error(`Failed to fetch connectors: ${res.statusText}`)
  const data = await res.json()
  return Array.isArray(data?.connectors) ? data.connectors : []
}

export async function setSessionMcp(
  sessionId: string,
  selection: Record<string, boolean>,
): Promise<SessionConnector[]> {
  const res = await fetch(`${BASE}/api/sessions/${sessionId}/mcp`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ selection }),
  })
  if (!res.ok) throw new Error(`Failed to update connectors: ${res.statusText}`)
  const data = await res.json()
  return Array.isArray(data?.connectors) ? data.connectors : []
}

export async function fetchHistory(sessionId: string): Promise<HistoryResponse> {
  const res = await fetch(`${BASE}/api/history?session_id=${sessionId}`)
  if (!res.ok) throw new Error(`Failed to fetch history: ${res.statusText}`)
  const data = await res.json()
  // Backend returns messages array directly, wrap it
  const raw = Array.isArray(data) ? data : (data?.messages ?? [])
  return { messages: (raw as any[]).map(toMessage) }
}

// Translates a stored message to the frontend shape (backend created_at →
// createdAt, per this codebase's naming split).
function toMessage(m: any): Message {
  return {
    id: typeof m.id === 'number' ? m.id : undefined,
    role: m.role,
    content: m.content,
    createdAt: m.created_at || undefined,
    usage: m.usage || undefined,
    authorId: m.author_id || undefined,
    authorName: m.author_name || undefined,
    turnId: m.turn_id || undefined,
  }
}

export interface SearchTerm {
  text: string
  // Also matches longer words that start with it.
  prefix?: boolean
}

export interface ChatSearchHit {
  session_id: string
  title: string
  project?: string
  temporary?: boolean
  updated_at: string
  // False when the chat matched only allowing for typos.
  exact: boolean
  title_match?: boolean
  matches: number
  message?: {
    id: number
    role: 'user' | 'assistant'
    author_name?: string
    created_at: string
    snippet: string
  }
  // The chat's first message, when only its title matched.
  excerpt?: string
}

export interface ChatSearchResult {
  chats: ChatSearchHit[]
  total: number
  offset: number
  match: 'all' | 'any'
  terms: SearchTerm[]
  variants: string[]
}

/** Searches the chats' titles and messages; from and to are RFC 3339. */
export async function searchChats(params: {
  q: string; from?: string; to?: string; offset?: number; limit?: number
}): Promise<ChatSearchResult> {
  const qs = new URLSearchParams({ q: params.q })
  if (params.from) qs.set('from', params.from)
  if (params.to) qs.set('to', params.to)
  if (params.offset) qs.set('offset', String(params.offset))
  if (params.limit) qs.set('limit', String(params.limit))
  const res = await fetch(`${BASE}/api/search?${qs}`)
  const data = await res.json().catch(() => null)
  if (!res.ok) throw new Error(data?.error || "Search isn't available right now. Try again in a moment.")
  return data as ChatSearchResult
}

export async function getSessionConfig(sessionId: string): Promise<SessionConfig> {
  const res = await fetch(`${BASE}/api/sessions/${sessionId}/config`)
  if (!res.ok) throw new Error(`Failed to get session config: ${res.statusText}`)
  const cfg = await res.json()
  if (cfg?.workdir && !cfg.workspace) cfg.workspace = cfg.workdir
  return cfg
}

export async function updateSessionConfig(sessionId: string, config: SessionConfig): Promise<void> {
  const payload = toBackendSessionConfig(config)
  const res = await fetch(`${BASE}/api/sessions/${sessionId}/config`, {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(payload),
  })
  if (!res.ok) throw new Error(`Failed to update session config: ${res.statusText}`)
}

export async function undoLastTurn(sessionId: string): Promise<void> {
  const res = await fetch(`${BASE}/api/sessions/${sessionId}/last`, { method: 'DELETE' })
  if (!res.ok) throw new Error(`Failed to undo: ${res.statusText}`)
}

export async function exportSession(sessionId: string): Promise<any> {
  const res = await fetch(`${BASE}/api/sessions/${sessionId}/export`)
  if (!res.ok) throw new Error(`Failed to export session: ${res.statusText}`)
  return res.json()
}

export async function fetchModels(): Promise<string[]> {
  const res = await fetch(`${BASE}/api/models`)
  if (!res.ok) throw new Error(`Failed to fetch models: ${res.statusText}`)
  const data = await res.json()
  return Array.isArray(data) ? data : []
}

export async function fetchAgents(): Promise<AgentInfo[]> {
  const res = await fetch(`${BASE}/api/agents`)
  if (!res.ok) throw new Error(`Failed to fetch agents: ${res.statusText}`)
  const data = await res.json()
  return Array.isArray(data) ? data : []
}

// ── Skills ─────────────────────────────────────────────────────────
// The list is OpenCode's own enumeration, proxied by the server, so the client
// never scans or maintains one. SKILL.md bodies are stripped server-side: the
// picker only needs a name and a description, and the body is injected into
// the turn on send.

export interface SkillInfo {
  id: string
  name: string
  description: string
}

// `available` distinguishes "this workspace has no skills" from "we could not
// ask" — usually because OpenCode is still starting. They need different copy;
// telling someone with a dozen skills that they have none is worse than saying
// nothing yet.
export async function fetchSkills(sessionId?: string): Promise<{ skills: SkillInfo[]; available: boolean }> {
  const qs = sessionId ? `?session_id=${encodeURIComponent(sessionId)}` : ''
  const res = await fetch(`${BASE}/api/skills${qs}`)
  if (!res.ok) return { skills: [], available: false }
  const data = await res.json()
  return {
    skills: Array.isArray(data?.skills) ? data.skills : [],
    available: data?.available !== false,
  }
}

// ── Saved prompts ──────────────────────────────────────────────────
// The New Chat starter chips are a user-owned, persisted set. The wire format
// uses snake_case agent fields; these helpers map to/from the camelCase client
// shape (mirroring the workdir/agent naming split elsewhere in this module).

export async function fetchSavedPrompts(): Promise<SavedPrompt[]> {
  const res = await fetch(`${BASE}/api/saved-prompts`)
  if (!res.ok) throw new Error(`Failed to fetch saved prompts: ${res.statusText}`)
  const data = await res.json()
  const list = (data?.saved_prompts ?? []) as SavedPromptWire[]
  return Array.isArray(list) ? list.map(fromWireSavedPrompt) : []
}

export interface SavedPromptInput {
  name: string
  prompt: string
  agentKind: 'default' | 'thinking' | 'custom'
  agentId?: string
}

async function savedPromptError(res: Response): Promise<Error> {
  let msg = res.statusText
  try {
    const body = await res.json()
    if (body?.error) msg = body.error
  } catch { /* keep statusText */ }
  return new Error(msg)
}

export async function createSavedPrompt(input: SavedPromptInput): Promise<SavedPrompt> {
  const res = await fetch(`${BASE}/api/saved-prompts`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      name: input.name,
      prompt: input.prompt,
      agent_kind: input.agentKind,
      agent_id: input.agentId || '',
    }),
  })
  if (!res.ok) throw await savedPromptError(res)
  return fromWireSavedPrompt(await res.json())
}

export async function updateSavedPrompt(id: string, input: SavedPromptInput): Promise<SavedPrompt> {
  const res = await fetch(`${BASE}/api/saved-prompts/${id}`, {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({
      name: input.name,
      prompt: input.prompt,
      agent_kind: input.agentKind,
      agent_id: input.agentId || '',
    }),
  })
  if (!res.ok) throw await savedPromptError(res)
  return fromWireSavedPrompt(await res.json())
}

export async function deleteSavedPrompt(id: string): Promise<void> {
  const res = await fetch(`${BASE}/api/saved-prompts/${id}`, { method: 'DELETE' })
  if (!res.ok && res.status !== 204) throw await savedPromptError(res)
}

export async function reorderSavedPrompts(ids: string[]): Promise<SavedPrompt[]> {
  const res = await fetch(`${BASE}/api/saved-prompts/reorder`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ ids }),
  })
  if (!res.ok) throw await savedPromptError(res)
  const data = await res.json()
  const list = (data?.saved_prompts ?? []) as SavedPromptWire[]
  return Array.isArray(list) ? list.map(fromWireSavedPrompt) : []
}

export async function fetchModelStats(): Promise<ModelStats> {
  const res = await fetch(`${BASE}/api/model-stats`)
  if (!res.ok) throw new Error(`Failed to fetch model stats: ${res.statusText}`)
  return res.json()
}

export interface VersionInfo {
  app: string
  buildTime: string
  version: string // opencode CLI version
}

export async function fetchVersionInfo(): Promise<VersionInfo> {
  const res = await fetch(`${BASE}/api/version`)
  if (!res.ok) return { app: 'unknown', buildTime: 'unknown', version: 'unknown' }
  return res.json()
}

// ── Usage analytics ──
// Whether the main page loads Pendo, and with which IDs. The IDs are hashes:
// the server never sends the owner's name or email address.
export interface AnalyticsConfig {
  enabled: boolean
  reason?: string
  appId?: string
  host?: string
  visitor?: {
    id: string
    person_id?: string
    kwa_version: string
    central_config: boolean
    config_project: string
  }
  account?: { id: string; platform: string }
}

export async function fetchAnalyticsConfig(): Promise<AnalyticsConfig> {
  const res = await fetch(`${BASE}/api/analytics`)
  if (!res.ok) return { enabled: false, reason: `HTTP ${res.status}` }
  return res.json()
}

// ── Workspace update ──
// Whether the platform has a newer image for this workspace, from the owner's
// unread notifications in the SecurSpaces console.
export interface WorkspaceUpdate {
  available: boolean
  reason?: string
  id?: string
  tag?: string
  at?: string
  console_url?: string
}

export async function fetchWorkspaceUpdate(): Promise<WorkspaceUpdate> {
  const res = await fetch(`${BASE}/api/workspace/update`, { cache: 'no-store' })
  if (!res.ok) return { available: false, reason: `HTTP ${res.status}` }
  return res.json()
}

export async function dismissWorkspaceUpdate(id: string): Promise<void> {
  const res = await fetch(`${BASE}/api/workspace/update/dismiss`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ id }),
  })
  if (!res.ok) throw new Error((await res.json().catch(() => ({}))).error || "Couldn't dismiss it. Try again.")
}

// ── Diagnostics ──
// Read-only troubleshooting data. The server redacts credentials before
// anything reaches here.
export interface DiagnosticsLastRun {
  at: string
  duration_ms: number
  ok: boolean
  error?: string
  skipped: boolean
  skip_reason?: string
  stale: boolean
  stale_reason?: string
  commit: { hash: string; date: string; subject: string } | null
  counts: Record<string, number>
  warnings: string[]
}

export interface DiagnosticsReport {
  generated_at: string
  app: {
    version: string
    build_time: string
    go_version: string
    platform: string
    started_at: string
    uptime_seconds: number
    status: string
    opencode_ready: boolean
  }
  opencode: {
    version: string
    pinned: string
    matches_pin: boolean
    bin: string
    log_dir: string
    config_dir: string
    platform_dir: string
  }
  config: {
    enabled: boolean
    project: string
    source: string
    source_kind: '' | 'git' | 'local'
    last_run: DiagnosticsLastRun | null
    applied: DiagnosticsLastRun | null
    refresh: RefreshState | null
    hidden: { kind: 'agent' | 'skill' | 'connector'; name: string }[]
    kept_defaults: string[]
  }
  providers: {
    mode: string
    fallback_reason?: string
    items: {
      id: string
      label: string
      authenticated: boolean
      reachability: '' | 'ok' | 'unreachable'
      note?: string
      checked_at?: string
      models: number
      auth_note?: string
      sign_in?: { account?: string; expires_at?: string; refreshed_at?: string; error?: string }
    }[]
    model_count: number
    default_model: string
    presets: Record<string, string>
  }
  connectors: {
    total: number
    on: number
    connected: number
    not_connected: string[]
    assigned: number
    status_known: boolean
  }
  telemetry: {
    collectors: DiagnosticsCollector[]
    problems: { provider: string; error: string }[]
  }
  // Older servers omit it.
  analytics?: { enabled: boolean; reason?: string; account?: string; host?: string }
  // Memory and reminders, in counts.
  assistant?: {
    memory: 'on' | 'off' | 'off_admin'
    notes_added: number
    notes_asked: number
    notes_learned: number
    notes_proposed: number
    changes: number
    read_failing: number
    read_error?: string
    reminders: number
    outlook: '' | 'ask' | 'always' | 'never'
    outlook_connected: boolean
    outlook_failing: number
    profile?: 'in_use' | 'off' | 'not_connected' | 'not_read'
    profile_error?: string
  }
  settings: { name: string; value: string; from?: string }[]
  old_settings: string[]
  paths: { label: string; path: string }[]
}

export interface DiagnosticsCollector {
  endpoint: string
  providers: string[]
  content: string[]
  last_attempt: string | null
  last_success: string | null
  last_error?: string
  queued: number
  dropped: number
}

export interface DiagnosticsDisk {
  path: string
  free_bytes: number
  total_bytes: number
  items: { label: string; path: string; bytes: number; partial: boolean }[]
}

export type LogSource = 'kwa' | 'opencode'

export interface LogTail {
  source: LogSource
  paths: string[]
  lines: string[]
  truncated: boolean
}

async function diagnosticsJSON<T>(path: string): Promise<T> {
  const res = await fetch(`${BASE}${path}`, { cache: 'no-store' })
  if (!res.ok) throw new Error(`Diagnostics request failed (${res.status})`)
  return res.json() as Promise<T>
}

export const fetchDiagnostics = () => diagnosticsJSON<DiagnosticsReport>('/api/diagnostics')
export const fetchDiagnosticsDisk = () => diagnosticsJSON<DiagnosticsDisk>('/api/diagnostics/disk')
export const fetchDiagnosticsLog = (source: LogSource, lines = 1000) =>
  diagnosticsJSON<LogTail>(`/api/diagnostics/log?source=${source}&lines=${lines}`)
export const diagnosticsLogDownloadUrl = (source: LogSource) =>
  `${BASE}/api/diagnostics/log?source=${source}&download=1`

export interface RefreshState {
  running: boolean
  step?: string
  started_at: string
  finished_at?: string
  ok: boolean
  error?: string
}

export const fetchRefreshState = () =>
  diagnosticsJSON<{ refresh: RefreshState | null }>('/api/diagnostics/refresh-config').then((r) => r.refresh)

// Starts a refresh of the central configuration; it runs in the background.
export async function startConfigRefresh(): Promise<RefreshState> {
  const res = await fetch(`${BASE}/api/diagnostics/refresh-config`, { method: 'POST' })
  const body = await res.json().catch(() => ({}))
  if (!res.ok) throw new Error(body.error || `Refresh failed to start (${res.status})`)
  return body.refresh
}

// File APIs
export interface BrowseResponse {
  path: string
  parent: string
  // A folder's mod_time is the newest change at or under it.
  dirs: Array<{ name: string; path: string; mod_time?: string }>
  files: Array<{ name: string; path: string; size: number; mod_time?: string }>
}

export interface UploadedFile {
  name: string
  path: string
  size: number
}

export interface UploadResponse {
  ok: boolean
  uploaded: UploadedFile[]
}

export async function browseFiles(path: string): Promise<FileEntry[]> {
  return browseEntries(await browseFolder(path))
}

// browseFolder lists a folder. Its parent is "" at the top of what can be
// opened, and a folder out of reach is refused with the reason.
export async function browseFolder(path: string): Promise<BrowseResponse> {
  const res = await fetch(`${BASE}/api/browse?path=${encodeURIComponent(path)}`)
  if (!res.ok) throw new Error((await res.text().catch(() => '')).trim() || `Failed to browse: ${res.statusText}`)
  return res.json()
}

// browseEntries flattens a browse answer into one list, folders first.
export function browseEntries(data: BrowseResponse): FileEntry[] {
  const entries: FileEntry[] = []
  for (const d of data.dirs) {
    entries.push({ name: d.name, path: d.path, is_dir: true, size: 0, mod_time: d.mod_time ?? '' })
  }
  for (const f of data.files) {
    entries.push({ name: f.name, path: f.path, is_dir: false, size: f.size, mod_time: f.mod_time ?? '' })
  }
  return entries
}

export async function viewFile(path: string): Promise<FileViewResponse> {
  const res = await fetch(`${BASE}/api/files/view?path=${encodeURIComponent(path)}`)
  if (!res.ok) throw new Error(`Failed to view file: ${res.statusText}`)
  return res.json()
}

export async function saveFile(path: string, content: string): Promise<void> {
  const res = await fetch(`${BASE}/api/files/save`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ path, content }),
  })
  if (!res.ok) throw new Error(`Failed to save file: ${res.statusText}`)
}

export async function createDirectory(path: string, unique = false): Promise<string> {
  const res = await fetch(`${BASE}/api/files/directory`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ path, unique }),
  })
  if (!res.ok) throw new Error(`Failed to create folder: ${res.statusText}`)
  const data = await res.json()
  return data.path
}

export async function deletePath(path: string): Promise<void> {
  const res = await fetch(`${BASE}/api/files/delete`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ path }),
  })
  if (!res.ok) {
    const text = await res.text().catch(() => '')
    throw new Error(text || `Failed to delete: ${res.statusText}`)
  }
}

export async function renamePath(src: string, dest: string): Promise<string> {
  const res = await fetch(`${BASE}/api/files/rename`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ src, dest }),
  })
  if (!res.ok) {
    const text = await res.text().catch(() => '')
    throw new Error(text || `Failed to rename: ${res.statusText}`)
  }
  const data = await res.json()
  return data.path
}

// Copies a file beside itself (foo.txt -> foo_copy.txt) and returns the copy's path.
// A link that runs an HTML file's scripts on the preview's own origin.
export interface PreviewLink {
  url: string
  origin: string
  expires: string
}

// Fails with the server's reason, "Scripts are off in this preview: …", when
// there's no preview app to run them in.
export async function previewLink(path: string): Promise<PreviewLink> {
  const res = await fetch(`${BASE}/api/files/preview-link`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ path }),
  })
  let data: any = null
  try { data = await res.json() } catch { /* not JSON */ }
  if (!res.ok) throw new Error(data?.error || `Scripts are off in this preview (${res.status})`)
  return data as PreviewLink
}

export async function duplicatePath(src: string): Promise<string> {
  const res = await fetch(`${BASE}/api/files/duplicate`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ src }),
  })
  if (!res.ok) {
    const text = await res.text().catch(() => '')
    throw new Error(text || `Failed to duplicate: ${res.statusText}`)
  }
  const data = await res.json()
  return data.path
}

export async function uploadFiles(files: FileList | File[], targetDir?: string): Promise<UploadResponse> {
  const formData = new FormData()
  if (targetDir) formData.append('target_dir', targetDir)
  for (let i = 0; i < files.length; i++) {
    formData.append('files', files[i])
  }
  const res = await fetch(`${BASE}/api/files/upload`, { method: 'POST', body: formData })
  if (!res.ok) throw new Error(`Failed to upload: ${res.statusText}`)
  return res.json()
}

export function downloadFileUrl(path: string): string {
  return `${BASE}/api/files/download?path=${encodeURIComponent(path)}`
}

export function rawFileUrl(path: string): string {
  return `${BASE}/api/files/raw?path=${encodeURIComponent(path)}`
}

// A PDF of a PowerPoint, Word or Excel file, converted by LibreOffice.
export function officePreviewUrl(path: string): string {
  return `${BASE}/api/files/office-preview?path=${encodeURIComponent(path)}`
}

export interface OfficeInstallStatus {
  installing: boolean
  stage?: 'starting' | 'downloading' | 'unpacking' | 'checking'
  done?: number
  total?: number
  error?: string
}

export interface OfficeStatus {
  available: boolean
  version: string
  download_mb: number
  installed_mb: number
  install: OfficeInstallStatus
}

export async function fetchOfficeStatus(): Promise<OfficeStatus> {
  const res = await fetch(`${BASE}/api/office/status`, { cache: 'no-store' })
  if (!res.ok) throw new Error(`Failed to read the LibreOffice status: ${res.statusText}`)
  return res.json()
}

export async function installOffice(): Promise<void> {
  const res = await fetch(`${BASE}/api/office/install`, { method: 'POST' })
  if (!res.ok) throw new Error(`Failed to start the LibreOffice install: ${res.statusText}`)
}

// SSE streaming for chat
// `skill` is a skill armed in the composer for this one message. It
// travels with the prompt rather than in session config so that a turn which
// does not name a skill cannot have one.
export function streamChat(
  sessionId: string,
  prompt: string,
  onEvent: (event: string, data: any) => void,
  onDone: () => void,
  onError: (err: Error) => void,
  skill?: string,
): AbortController {
  return sseStream(`${BASE}/api/chat`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ session_id: sessionId, prompt, skill: skill || undefined }),
  }, onEvent, onDone, onError)
}

// attachChat reconnects to an in-flight (or recently-finished) chat stream
// for a session. Used after a page reload so work continues to display.
export function attachChat(
  sessionId: string,
  onEvent: (event: string, data: any) => void,
  onDone: () => void,
  onError: (err: Error) => void,
): AbortController {
  return sseStream(`${BASE}/api/sessions/${sessionId}/stream`, { method: 'GET' }, onEvent, onDone, onError)
}

// The open chat's live connection: every turn from now on, whoever
// started it. onDone means the connection closed.
export function followEvents(
  sessionId: string,
  onEvent: (event: string, data: any) => void,
  onDone: () => void,
  onError: (err: Error) => void,
): AbortController {
  return sseStream(`${BASE}/api/sessions/${encodeURIComponent(sessionId)}/events`, { method: 'GET' }, onEvent, onDone, onError)
}

export async function fetchActiveStreams(): Promise<string[]> {
  try {
    const res = await fetch(`${BASE}/api/sessions/active`)
    if (!res.ok) return []
    const data = await res.json()
    return Array.isArray(data.sessions) ? data.sessions : []
  } catch {
    return []
  }
}

// stopChat asks the server to stop an in-flight turn for a session (kills the
// backend process / aborts the remote opencode session and clears any queued
// follow-ups). Aborting the browser's SSE connection alone does NOT stop
// generation, because the server keeps the process alive so work survives a
// reload. Best-effort: failures are swallowed.
export async function stopChat(sessionId: string): Promise<void> {
  try {
    await fetch(`${BASE}/api/sessions/${sessionId}/stop`, { method: 'POST' })
  } catch {
    /* best-effort */
  }
}

// Server-side prompt queue ----------------------------------------------------

export interface ServerQueuedPrompt {
  id: string
  prompt: string
  enqueued_at: string
  // A guest who queued it; absent for the owner.
  author_name?: string
}

export interface ServerQueueState {
  session_id: string
  queue: ServerQueuedPrompt[]
  streaming: boolean
}

export async function fetchSessionQueue(sessionId: string): Promise<ServerQueueState | null> {
  try {
    const res = await fetch(`${BASE}/api/sessions/${sessionId}/queue`)
    if (!res.ok) return null
    return (await res.json()) as ServerQueueState
  } catch {
    return null
  }
}

export async function addToSessionQueue(
  sessionId: string,
  prompt: string,
  skill?: string,
): Promise<{ ok: boolean; queued: boolean; id?: string; queue_len: number } | null> {
  try {
    const res = await fetch(`${BASE}/api/sessions/${sessionId}/queue`, {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ prompt, skill: skill || undefined }),
    })
    if (!res.ok) return null
    return await res.json()
  } catch {
    return null
  }
}

export async function removeFromSessionQueue(sessionId: string, id: string): Promise<boolean> {
  try {
    const res = await fetch(`${BASE}/api/sessions/${sessionId}/queue/${encodeURIComponent(id)}`, {
      method: 'DELETE',
    })
    return res.ok
  } catch {
    return false
  }
}

export async function clearSessionQueue(sessionId: string): Promise<boolean> {
  try {
    const res = await fetch(`${BASE}/api/sessions/${sessionId}/queue`, { method: 'DELETE' })
    return res.ok
  } catch {
    return false
  }
}

function sseStream(
  url: string,
  init: RequestInit,
  onEvent: (event: string, data: any) => void,
  onDone: () => void,
  onError: (err: Error) => void,
): AbortController {
  const controller = new AbortController()

  fetch(url, { ...init, signal: controller.signal })
    .then(async (res) => {
      if (!res.ok) {
        if (res.status === 410) {
          onError(new ChatGoneError((await res.text()).trim()))
          return
        }
        const message = `Stream failed: ${res.statusText || res.status}`
        if (isBackendDownStatus(res.status)) {
          onError(backendUnavailable(message))
        } else {
          onError(new Error(message))
        }
        return
      }
      const contentType = res.headers.get('content-type') || ''
      if (!contentType.includes('text/event-stream')) {
        onError(backendUnavailable('Chat stream endpoint did not return backend events'))
        return
      }
      const reader = res.body!.getReader()
      const decoder = new TextDecoder()
      let buffer = ''
      let currentEvent = 'message'

      while (true) {
        const { done, value } = await reader.read()
        if (done) break
        buffer += decoder.decode(value, { stream: true })

        const lines = buffer.split('\n')
        buffer = lines.pop() || ''

        for (const line of lines) {
          if (line.startsWith('event: ')) {
            currentEvent = line.slice(7).trim()
          } else if (line.startsWith('data: ')) {
            const dataStr = line.slice(6)
            try {
              const data = JSON.parse(dataStr)
              onEvent(currentEvent, data)
            } catch {
              onEvent(currentEvent, dataStr)
            }
          } else if (line === '') {
            // Empty line = end of SSE event block, reset for next event
            currentEvent = 'message'
          }
        }
      }
      onDone()
    })
    .catch((err) => {
      if (err.name !== 'AbortError') {
        onError(backendUnavailable(errorMessage(err, 'Backend is not reachable')))
      }
    })

  return controller
}

export interface MeInfo {
  name: string
  email: string
  workspace_id?: string
  apps_domain?: string
  // Server-wide default backend for new sessions (always "opencode").
  default_backend?: 'opencode'
  // The base folder, where new chats, clones and the file view start.
  base_dir?: string
  // Chat sharing: whether chats can be shared here. Without it the Share action is
  // absent, not disabled.
  sharing_available?: boolean
  // Dictation: whether dictation works here. Without it the Dictate button is
  // absent, not disabled.
  voice_available?: boolean
}
export async function fetchMe(): Promise<MeInfo> {
  const res = await fetch(`${BASE}/api/me`)
  if (!res.ok) return { name: '', email: '' }
  return res.json()
}

// ── Sharing ──

export interface ShareParticipant {
  id: string
  name: string
  first_seen: string
  last_seen: string
  present: boolean
}

export interface ShareState {
  shared: boolean
  share_url: string
  online: boolean
  present: number
  participants: ShareParticipant[]
  // Why the link cannot be shown, when the chat is shared.
  problem?: string
  // Whether people in the chat may work with files; off by default.
  allow_files: boolean
  // The folder guests see with files on, or why files can't be turned on.
  files_folder?: string
  files_unavailable?: string
}

export interface ShareOptions {
  allow_files?: boolean
}

export interface ShareMember {
  id: number
  email: string
}

export interface ShareAudience {
  user_ids: number[]
  project: boolean
}

export interface AudienceState {
  members: ShareMember[]
  audience: ShareAudience
  app: boolean
}

export interface ShareActivity {
  session_id: string
  present: number
  streaming: boolean
  waiting: boolean
}

// The share routes answer failures with {error}, written for the owner.
async function shareCall<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(`${BASE}${path}`, {
    method,
    headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  let data: any = null
  try { data = await res.json() } catch { /* not JSON */ }
  if (!res.ok) throw new Error(data?.error || `Sharing request failed (${res.status})`)
  return data as T
}

const sharePath = (id: string) => `/api/sessions/${encodeURIComponent(id)}/share`

export const getShare = (id: string) => shareCall<ShareState>('GET', sharePath(id))
export const startShare = (id: string) => shareCall<ShareState>('PUT', sharePath(id))
export const stopShare = (id: string) => shareCall<ShareState>('DELETE', sharePath(id))
export const setShareOptions = (id: string, o: ShareOptions) => shareCall<ShareState>('PUT', sharePath(id), o)
export const getAudience = () => shareCall<AudienceState>('GET', '/api/share/audience')
export const putAudience = (a: ShareAudience) => shareCall<AudienceState>('PUT', '/api/share/audience', a)

export async function fetchShareActivity(): Promise<ShareActivity[]> {
  const data = await shareCall<{ sessions: ShareActivity[] }>('GET', '/api/share/activity')
  return data.sessions || []
}

// ── Shared files (artifacts) ──

export interface ArtifactFinding {
  // Blocking findings are loads the viewer refuses; the rest may not work.
  blocking: boolean
  what: string
  line: number
  // Further places with the same finding.
  more?: number
}

export type ArtifactStatus = 'shared' | 'off' | 'missing' | 'unavailable' | 'removed' | 'attention' | 'fixing'

export interface Artifact {
  id: string
  name: string
  path: string
  session_id: string
  chat_label: string
  url: string
  port: number
  allow_download: boolean
  shared_at: string
  updated: string
  size: number
  status: ArtifactStatus
  // Why it isn't shared as it should be, in words.
  problem?: string
  online: boolean
  findings: ArtifactFinding[]
  // Null when the platform wasn't asked: the request carried no credential.
  audience: ShareAudience | null
}

// A background turn making a file self-contained, in a chat of its own.
export interface ArtifactFix {
  id: string
  path: string
  name: string
  state: 'running' | 'done' | 'failed'
  // Why it failed, in words.
  problem?: string
  // What's left in a result that still isn't self-contained.
  findings: ArtifactFinding[]
  chat_id: string
  started_at: string
  finished_at?: string
}

export interface ArtifactList {
  artifacts: Artifact[]
  enabled: boolean
  limit: number
  problem?: string
  // The fixes running, for shared files or not.
  fixes: ArtifactFix[]
}

export interface ArtifactCheck {
  self_contained: boolean
  findings: ArtifactFinding[]
}

// A share refused because the file isn't self-contained, with what's wrong.
export class NotSelfContainedError extends Error {
  constructor(message: string, readonly findings: ArtifactFinding[]) {
    super(message)
    this.name = 'NotSelfContainedError'
  }
}

async function artifactCall<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(`${BASE}${path}`, {
    method,
    headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  let data: any = null
  try { data = await res.json() } catch { /* not JSON */ }
  if (!res.ok) {
    const msg = data?.error || `Sharing request failed (${res.status})`
    if (Array.isArray(data?.findings)) throw new NotSelfContainedError(msg, data.findings)
    throw new Error(msg)
  }
  return data as T
}

const artifactPath = (id: string) => `/api/artifacts/${encodeURIComponent(id)}`

export const listArtifacts = () => artifactCall<ArtifactList>('GET', '/api/artifacts')
export const checkArtifact = (sessionId: string, path: string) =>
  artifactCall<ArtifactCheck>('POST', '/api/artifacts/check', { session_id: sessionId, path })
export const shareArtifact = (sessionId: string, path: string, audience: ShareAudience, allowDownload: boolean) =>
  artifactCall<Artifact>('POST', '/api/artifacts', { session_id: sessionId, path, audience, allow_download: allowDownload })
export const setArtifactAudience = (id: string, audience: ShareAudience) =>
  artifactCall<Artifact>('PUT', `${artifactPath(id)}/audience`, audience)
export const setArtifactDownload = (id: string, allow: boolean) =>
  artifactCall<Artifact>('PUT', `${artifactPath(id)}/options`, { allow_download: allow })
export const repairArtifact = (id: string) => artifactCall<Artifact>('POST', `${artifactPath(id)}/repair`)
export const stopArtifact = (id: string) => artifactCall<{ ok: boolean }>('DELETE', artifactPath(id))
export const startArtifactFix = (sessionId: string, path: string) =>
  artifactCall<ArtifactFix>('POST', '/api/artifacts/fixes', { session_id: sessionId, path })
export const artifactFix = (id: string) =>
  artifactCall<ArtifactFix>('GET', `/api/artifacts/fixes/${encodeURIComponent(id)}`)

export async function artifactMembers(): Promise<ShareMember[]> {
  const data = await artifactCall<{ members: ShareMember[] }>('GET', '/api/artifacts/members')
  return data.members || []
}

// ── Git sync ──

export interface GitStatus {
  is_repo: boolean
  root?: string
  branch?: string
  upstream?: string
  ahead: number
  behind: number
  dirty: boolean
  has_remote: boolean
  last_message?: string
  last_sha?: string
  remote?: string
}

export interface GitOpResult {
  success: boolean
  output: string
  error?: string
  status: GitStatus
}

export async function fetchGitStatus(path: string): Promise<GitStatus> {
  const res = await fetch(`${BASE}/api/git/status?path=${encodeURIComponent(path)}`)
  if (!res.ok) {
    return { is_repo: false, ahead: 0, behind: 0, dirty: false, has_remote: false }
  }
  return res.json()
}

export async function gitPull(path: string): Promise<GitOpResult> {
  const res = await fetch(`${BASE}/api/git/pull`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ path }),
  })
  return res.json()
}

export async function gitPush(path: string): Promise<GitOpResult> {
  const res = await fetch(`${BASE}/api/git/push`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ path }),
  })
  return res.json()
}

// gitFetch contacts the remote (git fetch --prune) and returns the recomputed
// status, so status.behind reflects the LIVE remote (plain fetchGitStatus only
// reads the cached tracking ref). Used by the periodic remote-refresh.
export async function gitFetch(path: string): Promise<GitOpResult> {
  const res = await fetch(`${BASE}/api/git/fetch`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ path }),
  })
  return res.json()
}

export interface GitFileChange {
  path: string
  old_path?: string
  xy: string
  status: string
  staged: boolean
}

export async function fetchGitChanges(path: string): Promise<{ changes: GitFileChange[]; root: string }> {
  const res = await fetch(`${BASE}/api/git/changes?path=${encodeURIComponent(path)}`)
  if (!res.ok) return { changes: [], root: '' }
  return res.json()
}

export async function gitCommit(path: string, message: string, push = false): Promise<GitOpResult> {
  const res = await fetch(`${BASE}/api/git/commit`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ path, message, push, all: true }),
  })
  return res.json()
}

export interface GitCloneResult {
  success: boolean
  workspace?: string
  output: string
  error?: string
  // Set when the workspace refused the host before cloning.
  blocked?: 'no_token' | 'restricted'
  host?: string
  // The SecurSpaces page where a token for `host` is deployed.
  token_url?: string
}

export interface RepoInfo {
  name: string
  path: string
  branch?: string
  remote?: string
}

// discoverRepos lists local git repositories found under the base workspace
// (directories containing a .git folder), for the "Connect a repository" picker.
export async function discoverRepos(): Promise<RepoInfo[]> {
  const res = await fetch(`${BASE}/api/git/repos`)
  if (!res.ok) return []
  const data = await res.json().catch(() => ({ repos: [] }))
  return Array.isArray(data.repos) ? data.repos : []
}

// cloneRepo clones a git repository into a fresh folder under the base
// workspace and returns that folder to use as the chat's working directory.
export async function cloneRepo(url: string, name?: string): Promise<GitCloneResult> {
  const res = await fetch(`${BASE}/api/git/clone`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ url, name: name || '' }),
  })
  const data = await res.json().catch(() => ({ success: false, output: '', error: `HTTP ${res.status}` }))
  return data as GitCloneResult
}

// ── MCP servers ──

export interface McpServer {
  name: string
  type?: string
  transport?: string
  command?: string
  args?: string[]
  url?: string
  env?: Record<string, string>
  headers?: Record<string, string>
  timeout?: number
  // Whether opencode connects this server at all. Disabled servers stay
  // listed but none of their tools are exposed to the assistant.
  enabled?: boolean
  // How the server authenticates, classified server-side (internal/mcp
  // AuthKind): 'none' (anonymous), 'local' (runs on this machine), 'oauth',
  // 'copilot', 'setup', 'entra' (Microsoft, signed in by Knowledge Worker
  // Agent), or absent when unknown. Descriptive only — it never affects
  // whether a server is enabled.
  auth?: 'none' | 'local' | 'oauth' | 'copilot' | 'setup' | 'api-key' | 'entra' | string
  // Central connectors: true when the server comes from an artifact your organization
  // assigned, rather than from your own config. Provisioned servers can be
  // turned on and off (that choice lives in your Global and survives a
  // restart) but not edited or removed — the platform config dir is wiped and
  // recreated on every boot, so either action would silently undo itself.
  provisioned?: boolean
  // Run by Knowledge Worker Agent itself and rewritten at every start: switchable, not editable.
  owned?: boolean
  // Admin-authored text from the artifact. For 'setup' servers, where there is
  // no sign-in flow to fall back on, this is the only route forward.
  label?: string
  help?: string
  helpUrl?: string
  // Connector API keys: whether an 'api-key' server has your key stored. The key itself is
  // never sent back.
  key_saved?: boolean
  // One sentence on what the connector gives you, from the artifact or the catalogue.
  description?: string
  // From Knowledge Worker Agent's own catalogue (the starter set and GitHub).
  builtin?: boolean
  // The Microsoft sign-in Knowledge Worker Agent keeps for the server: its
  // account, why the connector can't use it, if it can't, and how many
  // connectors the sign-in covers.
  microsoft?: { account?: string; failed?: string; shared?: number }
  // The connectors that sign in with the same Microsoft app, shown as one row,
  // and the app's sign-in, which a connector turned on joins without signing
  // in again.
  group?: McpServerGroup
  [key: string]: any
}

export interface McpServerGroup {
  id: string
  label: string
  account?: string
  failed?: string
}

export interface McpAddRequest {
  name: string
  transport?: 'stdio' | 'http' | 'sse'
  command?: string
  args?: string[]
  url?: string
  env?: Record<string, string>
  headers?: Record<string, string>
  timeout?: number
}

export async function listMcpServers(): Promise<McpServer[]> {
  const res = await fetch(`${BASE}/api/mcp/servers`)
  if (!res.ok) throw new Error(`Failed to list MCP servers: ${res.statusText}`)
  const data = await res.json()
  return data.servers || []
}

export async function addMcpServer(req: McpAddRequest): Promise<void> {
  const res = await fetch(`${BASE}/api/mcp/servers`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(req),
  })
  if (!res.ok) {
    const err = await res.json().catch(() => ({ error: res.statusText }))
    throw new Error(err.error || `Failed to add MCP server`)
  }
}

// Edit a connector in place. Unlike addMcpServer it keeps the connector's
// on/off state, and it refuses a name that isn't configured.
export async function updateMcpServer(name: string, req: Omit<McpAddRequest, 'name'>): Promise<void> {
  const res = await fetch(`${BASE}/api/mcp/servers/${encodeURIComponent(name)}`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(req),
  })
  if (!res.ok) {
    const err = await res.json().catch(() => ({ error: res.statusText }))
    throw new Error(err.error || `Failed to update MCP server`)
  }
}

// Check a server before adding it. Never mutates — "Add connector"
// stays disabled until this succeeds, so the user can't store an address that
// was going to fail and then have to work out why from a row that reads "off".
//
// The payload is deliberately the same shape as McpAddRequest: the command line
// is split here, once, so the probe and the add can't disagree about how it
// tokenizes.
export interface McpProbeRequest {
  transport?: 'stdio' | 'http' | 'sse'
  url?: string
  headers?: Record<string, string>
  command?: string
  args?: string[]
  env?: Record<string, string>
  /** The server being edited, whose saved values a check may use. */
  name?: string
}

export interface McpProbeResult {
  ok: boolean
  // The name the server reports for itself. Used to pre-fill the name field.
  name?: string
  version?: string
  tools: string[]
  // Reachable, but answered 401/403 — it will ask for sign-in once turned on.
  // Not a failure: it is worth adding.
  requires_auth: boolean
  // A sentence for the user. Never the server's response body.
  error?: string
}

export async function probeMcpServer(req: McpProbeRequest): Promise<McpProbeResult> {
  const res = await fetch(`${BASE}/api/mcp/probe`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(req),
  })
  if (!res.ok) {
    const err = await res.json().catch(() => ({ error: res.statusText }))
    return { ok: false, tools: [], requires_auth: false, error: err.error || 'Check failed' }
  }
  return res.json()
}

export async function removeMcpServer(name: string): Promise<void> {
  const res = await fetch(`${BASE}/api/mcp/servers/${encodeURIComponent(name)}`, {
    method: 'DELETE',
  })
  if (!res.ok) {
    const err = await res.json().catch(() => ({ error: res.statusText }))
    throw new Error(err.error || `Failed to remove MCP server`)
  }
}

// Enable or disable a configured MCP server. Disabling keeps it in the list
// but stops opencode connecting it, so its tools are hidden from the assistant.
export async function setMcpServerEnabled(name: string, enabled: boolean): Promise<void> {
  const res = await fetch(`${BASE}/api/mcp/servers/${encodeURIComponent(name)}/enabled`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ enabled }),
  })
  if (!res.ok) {
    const err = await res.json().catch(() => ({ error: res.statusText }))
    throw new Error(err.error || `Failed to update MCP server`)
  }
}

// Turns several connectors on or off with one change, such as every connector
// of a Microsoft sign-in.
export async function setMcpServersEnabled(names: string[], enabled: boolean): Promise<void> {
  const res = await fetch(`${BASE}/api/mcp/enabled`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ names, enabled }),
  })
  if (!res.ok) {
    const err = await res.json().catch(() => ({ error: res.statusText }))
    throw new Error(err.error || 'Failed to update connectors')
  }
}

// ── MCP personal API keys ──

async function mcpKeyCall(method: 'PUT' | 'DELETE', name: string, key?: string): Promise<void> {
  const res = await fetch(`${BASE}/api/mcp/servers/${encodeURIComponent(name)}/key`, {
    method,
    headers: key === undefined ? undefined : { 'Content-Type': 'application/json' },
    body: key === undefined ? undefined : JSON.stringify({ key }),
  })
  if (!res.ok) {
    const err = await res.json().catch(() => ({ error: res.statusText }))
    throw new Error(err.error || 'The key could not be changed.')
  }
}

export const saveMcpServerKey = (name: string, key: string) => mcpKeyCall('PUT', name, key)
export const removeMcpServerKey = (name: string) => mcpKeyCall('DELETE', name)

// ── MCP OAuth sign-in / sign-out ──
// Drives `opencode mcp auth|logout <name>`. The auth flow prints an
// authorization URL and blocks waiting for the browser callback; the frontend
// starts it, shows the URL, and polls /auth/info until done.

export interface McpAuthInfo {
  server: string
  running: boolean
  done: boolean
  success: boolean
  verify_url?: string
  output?: string
  error?: string
  started_at?: string
  // 'entra' when Knowledge Worker Agent signs in to Microsoft itself.
  method?: string
  // Who a Microsoft sign-in signed in as.
  account?: string
}

// Reads one server's authenticated state. `fresh` forces a live check rather
// than the cache — needed right after a sign-in, when the cache can still be
// answering from before the token existed.
export async function fetchMcpServerStatus(
  name: string,
  opts?: { fresh?: boolean },
): Promise<{ server: string; authenticated: boolean }> {
  const q = opts?.fresh ? '?fresh=1' : ''
  const res = await fetch(`${BASE}/api/mcp/servers/${encodeURIComponent(name)}/status${q}`, { cache: 'no-store' })
  if (!res.ok) return { server: name, authenticated: false }
  return res.json()
}

// fetchAllMcpStatus returns the authenticated state of every known server in a
// single request. Prefer it over calling fetchMcpServerStatus in a loop:
// each per-server read can trigger its own `opencode mcp list`, so a list of N
// servers used to cost N CLI invocations to answer a question one covers.
//
// Keys are lowercased server names, matching the server-side cache. A server
// missing from the map has no known status — it is either disabled (opencode
// neither connects nor lists a disabled server) or not yet checked.
export async function fetchAllMcpStatus(opts?: { fresh?: boolean }): Promise<Record<string, boolean>> {
  const res = await fetch(`${BASE}/api/mcp/status${opts?.fresh ? '?fresh=1' : ''}`, { cache: 'no-store' })
  if (!res.ok) return {}
  const data = await res.json().catch(() => ({}))
  const out: Record<string, boolean> = {}
  for (const [name, value] of Object.entries(data.servers || {})) {
    out[name.toLowerCase()] = !!(value as { authenticated?: boolean })?.authenticated
  }
  return out
}

// Starts the flow. The two refusals — 409 when the connector is switched off,
// 400 for GitHub, which authenticates via the Copilot login and has no OAuth
// flow at all — answer `{error}` rather than an info object, so they are thrown
// with the server's own wording. Both messages already tell the user what to do
// instead; replacing them with "Sign-in failed" would be strictly worse.
export async function startMcpAuth(name: string): Promise<McpAuthInfo> {
  const res = await fetch(`${BASE}/api/mcp/servers/${encodeURIComponent(name)}/auth/start`, { method: 'POST' })
  const data = await res.json().catch(() => ({}))
  if (!res.ok) throw new Error(data?.error || `Could not start sign-in (HTTP ${res.status})`)
  return data as McpAuthInfo
}

export async function fetchMcpAuthInfo(name: string): Promise<McpAuthInfo> {
  const res = await fetch(`${BASE}/api/mcp/servers/${encodeURIComponent(name)}/auth/info`)
  return res.json()
}

export async function cancelMcpAuth(name: string): Promise<McpAuthInfo> {
  const res = await fetch(`${BASE}/api/mcp/servers/${encodeURIComponent(name)}/auth/cancel`, { method: 'POST' })
  return res.json()
}

// submitMcpAuthCallback delivers the pasted OAuth callback URL to opencode's
// local listener server-side (the browser can't reach 127.0.0.1 on the server),
// completing the sign-in.
export async function submitMcpAuthCallback(
  name: string,
  callbackUrl: string,
): Promise<{ ok: boolean; status_code?: number; info?: McpAuthInfo; error?: string }> {
  const res = await fetch(`${BASE}/api/mcp/servers/${encodeURIComponent(name)}/auth/callback`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ url: callbackUrl }),
  })
  return res.json()
}

// ── Connector Access ──
// Whether the agent may use only a connector's tools that read, all of them,
// or the user's own choice. opencode enforces it from the next message.

export type AccessPreset = 'read' | 'write' | 'custom'

export interface AccessTool {
  name: string
  title?: string
  description?: string
  // Whether the tool only reads, and what says so: the connector's
  // configuration, the server, or nothing (then it counts as making changes).
  reads: boolean
  source: 'config' | 'server' | 'unknown'
}

export interface ConnectorAccess {
  name: string
  label: string
  preset: AccessPreset
  // What the setting allows; for 'write', every tool.
  allow: string[]
  // 'read' when the administrator allows reading only.
  max?: string
  // What the tools that make changes do, for the confirmation.
  changes?: string
  tools: AccessTool[]
  listed?: string
  list_error?: string
}

async function accessRequest<T>(method: string, path: string, body?: unknown): Promise<T> {
  const res = await fetch(`${BASE}${path}`, {
    method,
    headers: body === undefined ? undefined : { 'Content-Type': 'application/json' },
    body: body === undefined ? undefined : JSON.stringify(body),
  })
  const data = await res.json().catch(() => ({}))
  if (!res.ok) throw new Error(data.error || res.statusText)
  return data as T
}

/** Every connector with an Access setting, by name: its setting and any cap. */
export async function fetchAccessSummary(): Promise<Record<string, { preset: AccessPreset; max?: string }>> {
  const data = await accessRequest<{ connectors?: Record<string, { preset: AccessPreset; max?: string }> }>('GET', '/api/mcp/access')
  return data.connectors || {}
}

export function fetchConnectorAccess(name: string): Promise<ConnectorAccess> {
  return accessRequest('GET', `/api/mcp/servers/${encodeURIComponent(name)}/access`)
}

export function saveConnectorAccess(name: string, preset: AccessPreset, allow?: string[]): Promise<ConnectorAccess> {
  return accessRequest('PUT', `/api/mcp/servers/${encodeURIComponent(name)}/access`,
    preset === 'custom' ? { preset, allow: allow || [] } : { preset })
}

export async function logoutMcpServer(name: string): Promise<{ ok: boolean; error?: string }> {
  const res = await fetch(`${BASE}/api/mcp/servers/${encodeURIComponent(name)}/logout`, { method: 'POST' })
  return res.json()
}

// ── Sign-in (GitHub device flow) ──
//
// The backend drives the sign-in over a PTY (GitHub device flow) and exposes a
// LoginInfo shape the login modal renders against /api/opencode/auth/*. This is
// the only sign-in flow.

export interface LoginInfo {
  running: boolean
  done: boolean
  success: boolean
  verify_url?: string
  user_code?: string
  output?: string
  error?: string
  started_at?: string
}

// ── Model providers ──
//
// One endpoint describes every provider the workspace offers, built-in or
// declared by the central config repo, so the Accounts modal, the model picker
// and the connected-state banner all read the same list instead of each
// hard-coding the two built-ins.

// How a provider is authenticated. Determines which Accounts row is rendered:
// the two built-ins keep their own login flows, `user-key` gets a key field,
// `managed` is read-only status because the platform supplies the key, `oidc`
// signs in through Knowledge Worker Agent's own sign-in, and `unsupported` is
// an artifact's type this version doesn't know.
export type ProviderAuthType =
  | 'oauth-device'
  | 'chatgpt-oauth'
  | 'gcloud-adc'
  | 'user-key'
  | 'managed'
  | 'oidc'
  | 'unsupported'

// Why a provider is not authenticated. `secret-not-provisioned` is the one that
// matters: telling a user to sign in to a managed provider is advice they
// cannot act on.
export type ProviderReason =
  | 'not-signed-in'
  | 'no-key'
  | 'secret-not-provisioned'
  | 'sign-in-expired'
  | 'config-invalid'
  | 'unsupported-auth'

/** An `oidc` provider's sign-in. Never a token. */
export interface ProviderSignIn {
  account?: string
  /** RFC 3339: when the token in use expires. */
  expiresAt?: string
  refreshedAt?: string
  /** Why the user has to sign in again. */
  error?: string
}

export interface ModelProvider {
  id: string
  label: string
  authType: ProviderAuthType
  authenticated: boolean
  reason?: ProviderReason
  /** Why the provider can't be used yet, in words, when the reason alone doesn't say. */
  authNote?: string
  signIn?: ProviderSignIn
  /** Built-ins keep their bespoke sign-in flows; config-declared ones do not. */
  builtin: boolean
  /** Admin-authored help text shown on the row. */
  help?: string
  /** Optional admin-authored link to the vendor's own instructions. Server-side
   *  sanitized to https:// before it reaches us. */
  helpUrl?: string
  /** Whether the provider answered when last probed. Independent of
   *  `authenticated`: valid credentials and a blocked network path look
   *  identical to an auth check. Absent means never probed. */
  reachability?: 'ok' | 'unreachable'
  /** The provider's own failure message — the only part a user can act on. */
  reachabilityNote?: string
  /** RFC 3339, absent when never probed. */
  reachabilityCheckedAt?: string
  /** One sentence on what the provider gives you. */
  description?: string
  /** A built-in with its own sign-in that also takes an API key. */
  acceptsKey?: boolean
  /** How such a provider is signed in: its own sign-in, or an API key. */
  authMethod?: 'oauth' | 'key'
  /** Whether this workspace can discard the provider's credentials itself. */
  canSignOut?: boolean
  /** Regional endpoints the administrator offers for this provider. */
  endpoints?: ProviderEndpoint[]
  /** The endpoint in use, and whether the workspace chose it rather than the user. */
  endpoint?: string
  endpointAuto?: boolean
  /** Where the provider's usage is reported, when the configuration asks for it. */
  telemetry?: ProviderTelemetry
}

export interface ProviderTelemetry {
  endpoint?: string
  /** What besides usage is sent: "prompts", "replies", "tool details", "tool content". */
  content?: string[]
  /** Set when the configuration is invalid; nothing is sent. */
  error?: string
  warnings?: string[]
}

export interface ProviderEndpoint {
  id: string
  label: string
  /** False until the endpoint has been tried. */
  measured: boolean
  reachable: boolean
  latencyMs?: number
}

export interface ProviderRegistry {
  /**
   * `builtin` — the shipped providers. `central` — declared by the config repo.
   * `fallback` — central was requested but nothing usable resolved, so the
   * built-ins are being offered instead and `fallbackReason` says why.
   */
  mode: 'builtin' | 'central' | 'fallback'
  providers: ModelProvider[]
  fallbackReason?: string
  /**
   * Default/Thinking nominations already resolved by the server against the
   * discovered model list. Empty in built-in mode, where the frontend's Claude
   * heuristic takes over.
   */
  presets: Record<string, string>
  /**
   * The model the server runs for a chat with no model of its own, '' before
   * models are discovered. Backs Default when nothing is nominated.
   */
  defaultModel?: string
}

export async function fetchProviders(): Promise<ProviderRegistry> {
  let res: Response
  try {
    res = await fetch(`${BASE}/api/providers`, { cache: 'no-store' })
  } catch (err) {
    throw backendUnavailable(errorMessage(err, 'Backend is not reachable'))
  }
  if (!res.ok) {
    if (isBackendDownStatus(res.status)) {
      throw backendUnavailable(`Provider list returned ${res.status}`)
    }
    return { mode: 'builtin', providers: [], presets: {} }
  }
  return readJSONResponse<ProviderRegistry>(res, 'Provider list')
}

export async function setProviderKey(id: string, key: string): Promise<{ error?: string }> {
  const res = await fetch(`${BASE}/api/providers/${encodeURIComponent(id)}/key`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ key }),
  })
  return res.json()
}

export async function removeProviderKey(id: string): Promise<{ error?: string }> {
  const res = await fetch(`${BASE}/api/providers/${encodeURIComponent(id)}/key`, {
    method: 'DELETE',
  })
  return res.json()
}

export async function signOutProvider(id: string): Promise<{ error?: string }> {
  const res = await fetch(`${BASE}/api/providers/${encodeURIComponent(id)}/signout`, {
    method: 'POST',
  })
  return res.json()
}

// The sign-in of an `oidc` provider: the page to open, and the address the
// browser lands on once the user has signed in, which they paste back.
export async function startProviderSignIn(id: string): Promise<{ url?: string; redirectUri?: string; error?: string }> {
  const res = await fetch(`${BASE}/api/providers/${encodeURIComponent(id)}/signin`, { method: 'POST' })
  return res.json()
}

export async function completeProviderSignIn(
  id: string,
  address: string,
): Promise<{ ok?: boolean; account?: string; error?: string }> {
  const res = await fetch(`${BASE}/api/providers/${encodeURIComponent(id)}/signin/complete`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ address }),
  })
  return res.json()
}

export async function cancelProviderSignIn(id: string): Promise<void> {
  await fetch(`${BASE}/api/providers/${encodeURIComponent(id)}/signin/cancel`, { method: 'POST' })
}

// Chooses a provider's regional endpoint, or 'auto' for the fastest. Choosing
// 'auto' measures every endpoint again, which takes up to a few seconds.
export async function setProviderEndpoint(id: string, endpoint: string): Promise<{ error?: string }> {
  const res = await fetch(`${BASE}/api/providers/${encodeURIComponent(id)}/endpoint`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ endpoint }),
  })
  return res.json()
}

export interface ProviderProbeResult {
  ok?: boolean
  reachability?: 'ok' | 'unreachable'
  reachabilityNote?: string
  error?: string
}

// Re-tests one provider now. Slow by nature — it makes a real request to the
// provider — so the caller should show a pending state rather than block.
export async function probeProvider(id: string): Promise<ProviderProbeResult> {
  const res = await fetch(`${BASE}/api/providers/${encodeURIComponent(id)}/probe`, {
    method: 'POST',
  })
  return res.json()
}

// The per-provider status fetchers that used to live here are gone: the
// registry above reports every provider's authenticated state in one call, so
// polling one endpoint per provider would have meant adding a request — and a
// store — for each new provider, which is the coupling the registry removes. The login
// flows below are unchanged; only status reporting moved.

export async function startOpencodeLogin(): Promise<LoginInfo> {
  const res = await fetch(`${BASE}/api/opencode/auth/login/start`, { method: 'POST' })
  return res.json()
}

export async function fetchOpencodeLoginInfo(): Promise<LoginInfo> {
  const res = await fetch(`${BASE}/api/opencode/auth/login/info`)
  return res.json()
}

export async function cancelOpencodeLogin(): Promise<LoginInfo> {
  const res = await fetch(`${BASE}/api/opencode/auth/login/cancel`, { method: 'POST' })
  return res.json()
}

// ── ChatGPT subscription sign-in ──
// opencode owns the OAuth attempt and credential storage. The server exposes only
// the authorization URL, a token-free attempt status, and a route to deliver
// the callback address the user pastes back (opencode's listener is on the
// workspace's loopback address, which the user's browser can't reach).

export interface ChatGPTLoginInfo {
  attempt_id: string
  verify_url: string
  error?: string
}

export interface ChatGPTLoginStatus {
  status: 'pending' | 'complete' | 'failed' | 'expired'
  error?: string
}

export async function startChatGPTLogin(): Promise<ChatGPTLoginInfo> {
  const res = await fetch(`${BASE}/api/openai/auth/login/start`, { method: 'POST' })
  return res.json()
}

export async function fetchChatGPTLoginStatus(attemptID: string): Promise<ChatGPTLoginStatus> {
  const res = await fetch(`${BASE}/api/openai/auth/login/${encodeURIComponent(attemptID)}`)
  return res.json()
}

export async function cancelChatGPTLogin(attemptID: string): Promise<{ ok?: boolean; error?: string }> {
  const res = await fetch(`${BASE}/api/openai/auth/login/${encodeURIComponent(attemptID)}/cancel`, {
    method: 'POST',
  })
  return res.json()
}

export async function sendChatGPTCallback(attemptID: string, url: string): Promise<{ ok?: boolean; error?: string }> {
  const res = await fetch(`${BASE}/api/openai/auth/login/${encodeURIComponent(attemptID)}/callback`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ url }),
  })
  return res.json()
}

// ── Sign-in with Google Cloud (Vertex AI / gcloud ADC) ──
//
// The backend drives `gcloud auth application-default login` over stdin/stdout
// pipes: it surfaces a consent URL (verify_url), then waits (awaiting_code) for
// the verification code the user pastes from their browser, which we POST back
// to /api/vertex/auth/login/code. This authenticates opencode's google-vertex
// provider and coexists with the GitHub sign-in above.

export interface VertexLoginInfo extends LoginInfo {
  awaiting_code?: boolean
}

export async function startVertexLogin(): Promise<VertexLoginInfo> {
  const res = await fetch(`${BASE}/api/vertex/auth/login/start`, { method: 'POST' })
  return res.json()
}

export async function fetchVertexLoginInfo(): Promise<VertexLoginInfo> {
  const res = await fetch(`${BASE}/api/vertex/auth/login/info`)
  return res.json()
}

export async function submitVertexLoginCode(code: string): Promise<VertexLoginInfo> {
  const res = await fetch(`${BASE}/api/vertex/auth/login/code`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ code }),
  })
  return res.json()
}

export async function cancelVertexLogin(): Promise<VertexLoginInfo> {
  const res = await fetch(`${BASE}/api/vertex/auth/login/cancel`, { method: 'POST' })
  return res.json()
}

// ── GitHub MCP token (Personal Access Token) ──
//
// The GitHub MCP server needs a properly-scoped token to read/write PRs, issues,
// and repos. The login token only carries read:user, so we let the user supply a
// PAT. The backend prefers env → stored PAT → login token, and reports which is
// active plus the token's validated scopes.

export type GitHubTokenSource = 'env' | 'stored' | 'login' | 'none'

export interface GitHubPatStatus {
  source: GitHubTokenSource
  has_stored: boolean
  login?: string
  scopes: string[]
  can_read_prs: boolean
  error?: string
}

export async function fetchGitHubPatStatus(): Promise<GitHubPatStatus> {
  const res = await fetch(`${BASE}/api/github/pat/status`, { cache: 'no-store' })
  return res.json()
}

export async function setGitHubPat(token: string): Promise<{ ok?: boolean; error?: string; check?: any }> {
  const res = await fetch(`${BASE}/api/github/pat`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ token }),
  })
  return res.json()
}

export async function clearGitHubPat(): Promise<{ ok?: boolean; error?: string; source?: GitHubTokenSource }> {
  const res = await fetch(`${BASE}/api/github/pat`, { method: 'DELETE' })
  return res.json()
}

// ── Tokens for skills ──
//
// A skill can declare a token it needs, such as a personal API token for a
// service its script calls. The agent gets the saved token as an environment
// variable. Values are never sent back.

export interface SkillToken {
  name: string
  label: string
  help?: string
  url?: string
  skills: string[]
  source: 'saved' | 'environment' | 'none'
}

export async function fetchSkillTokens(): Promise<{ tokens: SkillToken[]; skillsChecked: boolean }> {
  const res = await fetch(`${BASE}/api/skill-tokens`, { cache: 'no-store' })
  if (!res.ok) throw new Error((await res.json().catch(() => ({}))).error || `HTTP ${res.status}`)
  return res.json()
}

export async function saveSkillToken(name: string, value: string): Promise<{ ok?: boolean; error?: string }> {
  const res = await fetch(`${BASE}/api/skill-tokens/${encodeURIComponent(name)}`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ value }),
  })
  return res.json()
}

export async function removeSkillToken(name: string): Promise<{ ok?: boolean; error?: string }> {
  const res = await fetch(`${BASE}/api/skill-tokens/${encodeURIComponent(name)}`, { method: 'DELETE' })
  return res.json()
}

// ── Projects ────────────────────────────────────────────────────────
export interface Project {
  id: string
  name: string
  description: string
  workspace_path: string
  repo_url: string
  instructions: string
  data_sources: string[]
  mcp_selection?: Record<string, boolean>
  chat_count: number
  created_at: string
  updated_at: string
}

export async function fetchProjects(): Promise<Project[]> {
  const res = await fetch(`${BASE}/api/projects`)
  if (!res.ok) throw new Error(`Failed to fetch projects: ${res.statusText}`)
  const data = await res.json()
  return Array.isArray(data.projects) ? data.projects : []
}

export async function fetchProject(id: string): Promise<Project> {
  const res = await fetch(`${BASE}/api/projects/${id}`)
  if (!res.ok) throw new Error(`Failed to fetch project: ${res.statusText}`)
  return res.json()
}

// getProjectMcp returns the project's shared connector selection + live status.
// Shape matches SessionConnector.
export async function getProjectMcp(projectId: string): Promise<SessionConnector[]> {
  const res = await fetch(`${BASE}/api/projects/${projectId}/mcp`)
  if (!res.ok) throw new Error(`Failed to fetch project connectors: ${res.statusText}`)
  const data = await res.json()
  return Array.isArray(data?.connectors) ? data.connectors : []
}

// setProjectMcp updates the project's shared connector selection. The change
// applies to every chat in the project.
export async function setProjectMcp(
  projectId: string,
  selection: Record<string, boolean>,
): Promise<SessionConnector[]> {
  const res = await fetch(`${BASE}/api/projects/${projectId}/mcp`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ selection }),
  })
  if (!res.ok) throw new Error(`Failed to update project connectors: ${res.statusText}`)
  const data = await res.json()
  return Array.isArray(data?.connectors) ? data.connectors : []
}

export async function createProject(input: {
  name: string
  description?: string
  repo_url?: string
}): Promise<Project> {
  const res = await fetch(`${BASE}/api/projects`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(input),
  })
  const data = await res.json().catch(() => ({}))
  if (!res.ok) {
    throw new Error(data?.error || `Failed to create project: ${res.statusText}`)
  }
  return data as Project
}

export async function updateProject(
  id: string,
  patch: Partial<Pick<Project, 'name' | 'description' | 'instructions' | 'data_sources'>>,
): Promise<Project> {
  const res = await fetch(`${BASE}/api/projects/${id}`, {
    method: 'PATCH',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(patch),
  })
  const data = await res.json().catch(() => ({}))
  if (!res.ok) throw new Error(data?.error || `Failed to update project: ${res.statusText}`)
  return data as Project
}

// deleteProject removes a project. deleteChats also deletes the project's chats
// (default: they become loose chats). The shared workspace directory is left
// on disk regardless.
export async function deleteProject(id: string, deleteChats = false): Promise<void> {
  const q = deleteChats ? '?delete_chats=true' : ''
  const res = await fetch(`${BASE}/api/projects/${id}${q}`, { method: 'DELETE' })
  if (!res.ok) throw new Error(`Failed to delete project: ${res.statusText}`)
}

export async function fetchProjectChats(id: string): Promise<Session[]> {
  const res = await fetch(`${BASE}/api/projects/${id}/chats`)
  if (!res.ok) throw new Error(`Failed to fetch project chats: ${res.statusText}`)
  const data = await res.json()
  const list = Array.isArray(data.sessions) ? data.sessions : []
  return list.map((s: any) => ({
    id: s.session_id || s.id,
    name: s.label || s.name || '',
    model: s.model || '',
    mode: s.mode || '',
    workspace: s.workdir || s.workspace || '',
    backend: 'opencode',
    agent: s.agent || '',
    created_at: s.created_at || '',
    updated_at: s.updated_at || '',
    pinned: s.pinned || false,
    favorite: s.favorite || false,
    draft: typeof s.draft === 'string' ? s.draft : '',
    messages: s.messages || 0,
    deprecated: s.deprecated === true,
    project_id: id,
    project_starred: s.project_starred === true,
  }))
}

// createProjectChat starts a chat inside a project (shared workspace, inherited
// context). Returns the new session id.
export async function createProjectChat(projectId: string): Promise<string> {
  const res = await fetch(`${BASE}/api/projects/${projectId}/chats`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: '{}',
  })
  const data = await res.json().catch(() => ({}))
  if (!res.ok) throw new Error(data?.error || `Failed to create project chat: ${res.statusText}`)
  return data.session_id as string
}

export async function setProjectStar(sessionId: string, starred: boolean): Promise<void> {
  const res = await fetch(`${BASE}/api/sessions/${sessionId}/project-star`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ starred }),
  })
  if (!res.ok) throw new Error(`Failed to set project star: ${res.statusText}`)
}

// ── Project summarize ──

export interface SummarizeCandidate {
  session_id: string
  title: string
  messages: number
  updated_at: string
  active_last_week: boolean
}

export async function fetchSummarizeCandidates(projectId: string): Promise<SummarizeCandidate[]> {
  const res = await fetch(`${BASE}/api/projects/${projectId}/summarize/candidates`)
  const data = await res.json().catch(() => ({ chats: [] }))
  if (!res.ok) throw new Error(data?.error || `Failed to load chats: ${res.statusText}`)
  return Array.isArray(data.chats) ? data.chats : []
}

export interface SummarizeResult {
  ok: boolean
  session_id?: string
  file?: string
  chats_included?: number
  error?: string
}

export async function runSummarize(
  projectId: string,
  sessionIds: string[],
  instructions?: string,
): Promise<SummarizeResult> {
  const res = await fetch(`${BASE}/api/projects/${projectId}/summarize`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ session_ids: sessionIds, instructions: instructions || '' }),
  })
  const data = await res.json().catch(() => ({ ok: false, error: `HTTP ${res.status}` }))
  if (!res.ok) throw new Error(data?.error || `Summarize failed: ${res.statusText}`)
  return data as SummarizeResult
}

// ─────────────────────────────────────────────────────────────────────────────
// Agent Builder
//
// A separate management namespace (`/api/agent-builder/agents`) from the
// read-only selector feed (`/api/agents`). The backend owns the file's location
// and format; the frontend sends/receives one typed shape (AgentDraft) that
// mirrors internal/agents.agentPayload.
// ─────────────────────────────────────────────────────────────────────────────

// The three permission actions OpenCode recognizes.
export type PermissionAction = 'allow' | 'ask' | 'deny'

// The agent's OpenCode mode.
export type AgentMode = 'subagent' | 'primary' | 'all'

// The fixed set of 15 capability keys OpenCode's permission schema defines.
// Order matches internal/agentbuilder.PermissionCapabilities (canonical order).
export const AGENT_CAPABILITIES = [
  'read', 'edit', 'glob', 'grep', 'list', 'bash', 'task',
  'external_directory', 'todowrite', 'question', 'webfetch',
  'websearch', 'lsp', 'doom_loop', 'skill',
] as const
export type AgentCapability = (typeof AGENT_CAPABILITIES)[number]

// Permission block. `global` is the top-level "*" wildcard default (empty = no
// "*" key written, inherit defaults). `rules` holds per-capability overrides.
export interface AgentPermission {
  global?: PermissionAction | ''
  rules?: Partial<Record<AgentCapability, PermissionAction>>
}

// AgentDraft is the full editable agent shape sent to POST/PUT and returned by
// GET {id}. Optional numeric fields are null when unset (omitted from the file).
export interface AgentDraft {
  name: string
  description: string
  prompt: string
  model?: string
  mode?: AgentMode | ''
  temperature?: number | null
  top_p?: number | null
  steps?: number | null
  color?: string
  hidden?: boolean
  disable?: boolean
  permission?: AgentPermission | null
}

// AgentListItem is the summary row returned by the list endpoint and on save.
export interface AgentListItem {
  id: string
  name: string
  description: string
  filename: string
  hidden: boolean
  disable: boolean
}

// A single field-level validation problem (HTTP 422 body).
export interface AgentFieldError {
  field: string
  message: string
}

// AgentApiError carries the structured problem detail the builder API returns so
// the UI can surface field errors (422) and name collisions (409) precisely.
export class AgentApiError extends Error {
  status: number
  fields?: AgentFieldError[]
  slug?: string
  constructor(status: number, message: string, fields?: AgentFieldError[], slug?: string) {
    super(message)
    this.name = 'AgentApiError'
    this.status = status
    this.fields = fields
    this.slug = slug
  }
}

async function agentApiError(res: Response): Promise<AgentApiError> {
  const data = await res.json().catch(() => ({}))
  return new AgentApiError(
    res.status,
    data?.error || `Request failed: ${res.statusText}`,
    Array.isArray(data?.fields) ? data.fields : undefined,
    typeof data?.slug === 'string' ? data.slug : undefined,
  )
}

export async function listBuilderAgents(): Promise<AgentListItem[]> {
  const res = await fetch(`${BASE}/api/agent-builder/agents`)
  if (!res.ok) throw await agentApiError(res)
  const data = await res.json()
  return Array.isArray(data?.agents) ? data.agents : []
}

export async function getBuilderAgent(id: string): Promise<AgentDraft> {
  const res = await fetch(`${BASE}/api/agent-builder/agents/${encodeURIComponent(id)}`)
  if (!res.ok) throw await agentApiError(res)
  return (await res.json()) as AgentDraft
}

export async function createBuilderAgent(draft: AgentDraft): Promise<AgentListItem> {
  const res = await fetch(`${BASE}/api/agent-builder/agents`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(draft),
  })
  if (!res.ok) throw await agentApiError(res)
  return (await res.json()) as AgentListItem
}

export async function updateBuilderAgent(id: string, draft: AgentDraft): Promise<AgentListItem> {
  const res = await fetch(`${BASE}/api/agent-builder/agents/${encodeURIComponent(id)}`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(draft),
  })
  if (!res.ok) throw await agentApiError(res)
  return (await res.json()) as AgentListItem
}

export async function deleteBuilderAgent(id: string): Promise<void> {
  const res = await fetch(`${BASE}/api/agent-builder/agents/${encodeURIComponent(id)}`, {
    method: 'DELETE',
  })
  if (!res.ok) throw await agentApiError(res)
}

// Export triggers a browser download of the agent's `.md` (exactly what
// OpenCode consumes). Uses a blob so the Content-Disposition filename is honored.
export async function exportBuilderAgent(id: string, filename: string): Promise<void> {
  const res = await fetch(`${BASE}/api/agent-builder/agents/${encodeURIComponent(id)}/export`)
  if (!res.ok) throw await agentApiError(res)
  const blob = await res.blob()
  const url = URL.createObjectURL(blob)
  const a = document.createElement('a')
  a.href = url
  a.download = filename || `${id}.md`
  document.body.appendChild(a)
  a.click()
  a.remove()
  URL.revokeObjectURL(url)
}

// ImportPreview mirrors internal/agents.ImportPreview: the pre-adopt summary of
// an uploaded file. `valid` is false (with `errors`) when the file is malformed.
export interface ImportPreview {
  name: string
  slug: string
  filename: string
  description: string
  prompt: string
  permission: AgentPermission | null
  requires: string
  model: string
  model_available: boolean
  collision: boolean
  valid: boolean
  errors: AgentFieldError[]
}

export async function previewImportAgent(
  filename: string, content: string, name?: string,
): Promise<ImportPreview> {
  const res = await fetch(`${BASE}/api/agent-builder/import/preview`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ filename, content, name: name || '' }),
  })
  if (!res.ok) throw await agentApiError(res)
  return (await res.json()) as ImportPreview
}

export async function commitImportAgent(
  filename: string, content: string, name?: string,
): Promise<AgentListItem> {
  const res = await fetch(`${BASE}/api/agent-builder/import`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ filename, content, name: name || '' }),
  })
  if (!res.ok) throw await agentApiError(res)
  return (await res.json()) as AgentListItem
}

// Writing assists: one-shot model turns that rewrite the prompt or description.
// Both return only the improved text; the caller decides whether to apply it.
export async function polishAgentPrompt(
  input: { name?: string; description?: string; prompt: string },
): Promise<string> {
  const res = await fetch(`${BASE}/api/agent-builder/assist/prompt`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(input),
  })
  if (!res.ok) throw await agentApiError(res)
  return ((await res.json()) as { text: string }).text
}

export async function improveAgentDescription(
  input: { name?: string; description: string; prompt?: string },
): Promise<string> {
  const res = await fetch(`${BASE}/api/agent-builder/assist/description`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(input),
  })
  if (!res.ok) throw await agentApiError(res)
  return ((await res.json()) as { text: string }).text
}

// Chat composer "Optimize my prompt": a one-shot model turn that
// rewrites the user's draft to be clearer and more specific, returning only the
// improved text. The caller replaces the composer draft with it; nothing is sent.
export async function optimizeChatPrompt(prompt: string): Promise<string> {
  const res = await fetch(`${BASE}/api/chat/assist/prompt`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ prompt }),
  })
  if (!res.ok) throw await agentApiError(res)
  return ((await res.json()) as { text: string }).text
}

// ─────────────────────────────────────────────────────────────────────────────
// Dictation
// ─────────────────────────────────────────────────────────────────────────────

// A failed dictation call. `code` is the server's `error` field (`in_use`,
// `no_speech`, `engine_failed`, `not_found`, …) or `network` when the server
// could not be reached. `text` is the final text the server kept when the
// engine failed part-way through.
export class DictationError extends Error {
  constructor(readonly code: string, readonly status: number, readonly text = '') {
    super(code)
    this.name = 'DictationError'
  }
}

// The transcript so far. `final` never changes once returned; `live` is the
// guess at the last few seconds and may. `limit` means the two-minute cap was
// reached and the server will take no more audio.
export interface DictationProgress {
  final: string
  live: string
  limit: boolean
}

async function dictationFetch(path: string, init: RequestInit): Promise<Response> {
  let res: Response
  try {
    res = await fetch(`${BASE}/api/voice/dictations${path}`, init)
  } catch (e) {
    if ((e as Error).name === 'AbortError') throw e
    throw new DictationError('network', 0)
  }
  if (res.ok) return res
  let body: { error?: string; text?: string } = {}
  try { body = await res.json() } catch { /* not JSON, e.g. a proxy's error page */ }
  throw new DictationError(body.error || `http_${res.status}`, res.status, body.text || '')
}

export async function startDictation(): Promise<string> {
  const res = await dictationFetch('', { method: 'POST' })
  return ((await res.json()) as { id: string }).id
}

// Sends 16 kHz mono 16-bit little-endian samples and returns the transcript
// so far. Uploads must not overlap.
export async function sendDictationAudio(id: string, samples: Int16Array<ArrayBuffer>): Promise<DictationProgress> {
  const res = await dictationFetch(`/${encodeURIComponent(id)}/audio`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/octet-stream' },
    body: samples,
  })
  return (await res.json()) as DictationProgress
}

export async function stopDictation(id: string): Promise<string> {
  const res = await dictationFetch(`/${encodeURIComponent(id)}/stop`, { method: 'POST' })
  return ((await res.json()) as { text: string }).text
}

// Best effort: the server discards an abandoned dictation by itself after
// ten seconds without audio. keepalive lets it outlive a closing tab.
export function discardDictation(id: string): void {
  fetch(`${BASE}/api/voice/dictations/${encodeURIComponent(id)}`, { method: 'DELETE', keepalive: true })
    .catch(() => { /* the idle timeout covers it */ })
}

// ─────────────────────────────────────────────────────────────────────────────
// Scheduled tasks
// ─────────────────────────────────────────────────────────────────────────────

// Repeat cadence for a scheduled task. Mirrors the backend Repeat constants.
export type TaskRepeat = 'none' | 'daily' | 'weekdays' | 'weekly'

export interface ScheduledTask {
  id: string
  name: string
  prompt: string
  workdir: string
  repeat: TaskRepeat
  // Model id (provider/model) for this task's runs; empty = workspace default.
  model: string
  first_run_at: string
  next_run_at: string
  enabled: boolean
  pending_catchup_at: string
  created_at: string
  updated_at: string
  run_count: number
  // Human-readable schedule summary computed by the backend.
  summary: string
}

export interface TaskRun {
  id: string
  task_id: string
  session_id: string
  // scheduled | catch-up | manual
  trigger: string
  // running | succeeded | failed
  status: string
  error: string
  opened: boolean
  scheduled_for: string
  created_at: string
  updated_at: string
}

// The create/update request body. Times are RFC3339 in workspace-local time.
export interface ScheduledTaskInput {
  name?: string
  prompt: string
  workdir?: string
  repeat: TaskRepeat
  // Model id (provider/model); omit or empty for the workspace default.
  model?: string
  first_run_at: string
  enabled?: boolean
}

async function scheduledTaskError(res: Response): Promise<Error> {
  try {
    const data = await res.json()
    if (data && typeof data.error === 'string') return new Error(data.error)
  } catch { /* fall through */ }
  return new Error(`Request failed: ${res.statusText}`)
}

export async function fetchScheduledTasks(): Promise<ScheduledTask[]> {
  const res = await fetch(`${BASE}/api/scheduled-tasks`)
  if (!res.ok) throw await scheduledTaskError(res)
  const data = await res.json()
  return (data.tasks || []) as ScheduledTask[]
}

export async function createScheduledTask(input: ScheduledTaskInput): Promise<ScheduledTask> {
  const res = await fetch(`${BASE}/api/scheduled-tasks`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(input),
  })
  if (!res.ok) throw await scheduledTaskError(res)
  return (await res.json()) as ScheduledTask
}

export async function updateScheduledTask(
  id: string, input: ScheduledTaskInput,
): Promise<ScheduledTask> {
  const res = await fetch(`${BASE}/api/scheduled-tasks/${id}`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(input),
  })
  if (!res.ok) throw await scheduledTaskError(res)
  return (await res.json()) as ScheduledTask
}

export async function deleteScheduledTask(id: string): Promise<void> {
  const res = await fetch(`${BASE}/api/scheduled-tasks/${id}`, { method: 'DELETE' })
  if (!res.ok) throw await scheduledTaskError(res)
}

export async function setScheduledTaskEnabled(
  id: string, enabled: boolean,
): Promise<ScheduledTask> {
  const res = await fetch(`${BASE}/api/scheduled-tasks/${id}/enabled`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ enabled }),
  })
  if (!res.ok) throw await scheduledTaskError(res)
  return (await res.json()) as ScheduledTask
}

export async function runScheduledTaskNow(id: string): Promise<void> {
  const res = await fetch(`${BASE}/api/scheduled-tasks/${id}/run`, { method: 'POST' })
  if (!res.ok) throw await scheduledTaskError(res)
}

// Resolve a pending missed run: 'run' executes it now, 'skip' discards it.
export async function resolveScheduledTaskPending(
  id: string, action: 'run' | 'skip',
): Promise<ScheduledTask> {
  const res = await fetch(`${BASE}/api/scheduled-tasks/${id}/pending`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ action }),
  })
  if (!res.ok) throw await scheduledTaskError(res)
  return (await res.json()) as ScheduledTask
}

export async function fetchScheduledTaskRuns(id: string): Promise<TaskRun[]> {
  const res = await fetch(`${BASE}/api/scheduled-tasks/${id}/runs`)
  if (!res.ok) throw await scheduledTaskError(res)
  const data = await res.json()
  return (data.runs || []) as TaskRun[]
}

/** A reminder the user asked for. Times are RFC 3339 in its time zone. */
export interface Reminder {
  id: string
  text: string
  remind_at: string
  first_at?: string
  // When the thing itself is due: a date (YYYY-MM-DD) or a time.
  due_at?: string
  time_zone: string
  repeat: 'none' | 'daily' | 'weekdays' | 'weekly'
  state: 'pending' | 'due' | 'snoozed' | 'done' | 'cancelled'
  // The chat and turn the agent added it in.
  session_id?: string
  turn_id?: string
  notified_at?: string
  // Written out by the server: "Mon 24 Nov 2026, 09:00".
  when: string
  due?: string
  overdue: boolean
  created_at: string
  updated_at: string
  // The user's answer about Outlook: add, skip, or gone when they deleted
  // the event in Outlook; unset before they answer.
  outlook?: '' | 'add' | 'skip' | 'gone'
  // Why the last change to its Outlook event failed.
  outlook_error?: string
}

/** Whether reminders can go to Outlook now, and the setting ('' before the first answer). */
export interface OutlookStatus {
  available: boolean
  setting: '' | 'ask' | 'always' | 'never'
}

export async function fetchOutlook(): Promise<OutlookStatus> {
  return folderRequest<OutlookStatus>('GET', '/api/reminders/outlook')
}

export async function setOutlookSetting(setting: OutlookStatus['setting']): Promise<OutlookStatus> {
  return folderRequest<OutlookStatus>('PUT', '/api/reminders/outlook', { setting })
}

/** The user's answer for one reminder; setting sets that too. Adding answers once the event is made. */
export async function answerOutlook(
  id: string,
  add: boolean,
  setting?: OutlookStatus['setting'],
): Promise<{ reminder: Reminder; outlook: OutlookStatus }> {
  return folderRequest('POST', `/api/reminders/${encodeURIComponent(id)}/outlook`, { add, setting: setting || '' })
}

export interface ReminderList {
  reminders: Reminder[]
  // A reminder was ever added.
  used: boolean
  // The recall server is on, so the agent can add them.
  tools: boolean
  time_zone: string
}

/** The open reminders. */
export async function fetchReminders(): Promise<ReminderList> {
  const d = await folderRequest<Partial<ReminderList>>('GET', '/api/reminders')
  return { reminders: d.reminders || [], used: !!d.used, tools: !!d.tools, time_zone: d.time_zone || '' }
}

/** The reminders added in a chat, in any state. */
export async function fetchChatReminders(sessionId: string): Promise<Reminder[]> {
  const d = await folderRequest<{ reminders?: Reminder[] }>('GET', `/api/reminders?session_id=${encodeURIComponent(sessionId)}`)
  return d.reminders || []
}

export type ReminderAction = 'done' | 'move' | 'snooze' | 'edit' | 'cancel' | 'restore'

/** Changes a reminder; restore undoes the last change. Times are RFC 3339 or local YYYY-MM-DDTHH:MM. */
export async function updateReminder(
  id: string,
  action: ReminderAction,
  change: { remind_at?: string; text?: string; repeat?: string } = {},
): Promise<Reminder> {
  const d = await folderRequest<{ reminder: Reminder }>('POST', `/api/reminders/${encodeURIComponent(id)}/update`, { action, ...change })
  return d.reminder
}

/** Claims a due reminder's one notification: true for the window that shows it. */
export async function claimReminderNotice(id: string): Promise<boolean> {
  const d = await folderRequest<{ claimed?: boolean }>('POST', `/api/reminders/${encodeURIComponent(id)}/notified`)
  return !!d.claimed
}

/** Saves the browser's time zone as the owner's. */
export async function saveTimeZone(timeZone: string): Promise<void> {
  await folderRequest('PUT', '/api/time-zone', { time_zone: timeZone })
}

/** A note about the user. */
export interface MemoryNote {
  id: number
  kind: 'preference' | 'fact' | 'decision' | 'activity'
  // about: every chat gets it (a preference or fact; none from before scopes
  // means about); topic: a chat gets it when a message matches its triggers.
  scope?: 'about' | 'topic'
  // Kept out of anything for people outside the company.
  internal?: boolean
  text: string
  triggers: string
  importance: number
  // user: written or edited by the user; asked: the user asked the agent; agent: kept in the background.
  origin: 'user' | 'asked' | 'agent'
  session_id?: string
  chat_title?: string
  turn_id?: string
  project_id?: string
  state: 'active' | 'proposed' | 'superseded' | 'expired' | 'deleted'
  expires_at?: string
  superseded_by?: number
  // For a proposal: the note it would replace.
  replaces?: number
  created_at: string
  updated_at: string
}

/** A change memory made on its own, for Undo. */
export interface MemoryChange {
  id: number
  // learned: a batch, such as learning from past chats, with count notes.
  action: 'added' | 'replaced' | 'learned'
  count?: number
  entry_id: number
  replaced_id?: number
  session_id?: string
  chat_title?: string
  undone: boolean
  created_at: string
  note?: MemoryNote
  replaced?: MemoryNote
}

export interface MemoryState {
  notes: MemoryNote[]
  // The administrator left memory on.
  available: boolean
  // Let KWA remember things.
  on: boolean
  // The recall server is on, so the agent can keep notes.
  tools: boolean
  microsoft: MicrosoftProfileState
  learn: LearnState
}

/** The user's Microsoft profile, read by KWA while the People connector is on. */
export interface MicrosoftProfileState {
  available: boolean
  use: boolean
  profile?: { title?: string; department?: string; manager?: string; manager_title?: string; read_at: string }
}

/** Learning from past chats: once, when the user starts it. */
export interface LearnState {
  state: '' | 'running' | 'done' | 'failed'
  chats?: number
  read?: number
  notes?: number
  error?: string
  done_at?: string
  offered: boolean
  days: number
}

const NO_LEARN: LearnState = { state: '', offered: false, days: 30 }

export async function fetchMemory(): Promise<MemoryState> {
  const d = await folderRequest<Partial<MemoryState>>('GET', '/api/memory')
  return {
    notes: d.notes || [], available: d.available !== false, on: !!d.on, tools: !!d.tools,
    microsoft: d.microsoft || { available: false, use: true },
    learn: d.learn || NO_LEARN,
  }
}

export async function setMicrosoftProfile(use: boolean): Promise<MicrosoftProfileState> {
  return folderRequest<MicrosoftProfileState>('PUT', '/api/memory/microsoft', { use })
}

export async function fetchLearning(): Promise<LearnState> {
  return folderRequest<LearnState>('GET', '/api/memory/learn')
}

/** Starts learning from past chats; fails with the reason when it can't. */
export async function startLearning(): Promise<LearnState> {
  return folderRequest<LearnState>('POST', '/api/memory/learn')
}

/** What adding or editing a note sets. Without triggers, KWA takes them from the text. */
export interface MemoryNoteChange {
  kind?: MemoryNote['kind']
  scope?: 'about' | 'topic'
  text?: string
  triggers?: string
  internal?: boolean
}

export async function addMemoryNote(note: MemoryNoteChange & { kind: MemoryNote['kind']; text: string }): Promise<MemoryNote> {
  return (await folderRequest<{ note: MemoryNote }>('POST', '/api/memory/entries', note)).note
}

export async function editMemoryNote(id: number, change: MemoryNoteChange): Promise<MemoryNote> {
  return (await folderRequest<{ note: MemoryNote }>('PUT', `/api/memory/entries/${id}`, change)).note
}

export async function deleteMemoryNote(id: number): Promise<MemoryNote> {
  return (await folderRequest<{ note: MemoryNote }>('POST', `/api/memory/entries/${id}/delete`)).note
}

export async function restoreMemoryNote(id: number): Promise<MemoryNote> {
  return (await folderRequest<{ note: MemoryNote }>('POST', `/api/memory/entries/${id}/restore`)).note
}

export async function setMemoryOn(on: boolean): Promise<boolean> {
  return !!(await folderRequest<{ on?: boolean }>('PUT', '/api/memory/settings', { on })).on
}

/**
 * The notes kept in a chat, how many notes and reminders it has had in its
 * context, and how many notes were learned there.
 */
export async function fetchChatMemory(sessionId: string): Promise<{ notes: MemoryNote[]; used: number; learned: number }> {
  const d = await folderRequest<{ notes?: MemoryNote[]; used?: number; learned?: number }>('GET', `/api/memory/chats/${encodeURIComponent(sessionId)}`)
  return { notes: d.notes || [], used: d.used || 0, learned: d.learned || 0 }
}

export async function acceptMemoryNote(id: number): Promise<MemoryNote> {
  return (await folderRequest<{ note: MemoryNote }>('POST', `/api/memory/entries/${id}/accept`)).note
}

export async function dismissMemoryNote(id: number): Promise<MemoryNote> {
  return (await folderRequest<{ note: MemoryNote }>('POST', `/api/memory/entries/${id}/dismiss`)).note
}

/** The changes memory made on its own in the last 30 days, newest first. */
export async function fetchMemoryHistory(): Promise<MemoryChange[]> {
  return (await folderRequest<{ changes?: MemoryChange[] }>('GET', '/api/memory/history')).changes || []
}

export async function undoMemoryChange(id: number): Promise<void> {
  await folderRequest('POST', `/api/memory/history/${id}/undo`)
}

export async function forgetAllMemory(): Promise<void> {
  await folderRequest('POST', '/api/memory/forget-all')
}

export const MEMORY_EXPORT_URL = `${BASE}/api/memory/export`

/** Every task's runs that started, or stood in for an occurrence, in [from, to). */
export async function fetchScheduledRunsBetween(from: Date, to: Date): Promise<TaskRun[]> {
  const q = new URLSearchParams({ from: from.toISOString(), to: to.toISOString() })
  const res = await fetch(`${BASE}/api/scheduled-tasks/runs?${q}`)
  if (!res.ok) throw await scheduledTaskError(res)
  const data = await res.json()
  return (data.runs || []) as TaskRun[]
}

export async function markTaskRunOpened(runId: string): Promise<void> {
  const res = await fetch(`${BASE}/api/scheduled-tasks/runs/${runId}/opened`, { method: 'POST' })
  if (!res.ok) throw await scheduledTaskError(res)
}

// ── Workspace hygiene ──

/** A chat that has been idle long enough to be worth a second look. */
export interface TidyChat {
  kind: 'chat'
  id: string
  label: string
  /** RFC3339 timestamp of the last activity — the thing the user decides on. */
  last_activity: string
  idle_days: number
  message_count: number
  /** Size of the folder that would be removed with it; 0 when there is none. */
  size_bytes: number
  /** Empty when deleting the chat would not remove any folder. */
  workdir: string
  /** The user's own "this one matters" flag — shown as a star in the sidebar. */
  starred: boolean
}

/** A chat folder left behind on disk with no chat to attribute it to. */
export interface TidyOrphan {
  path: string
  name: string
  size_bytes: number
  modified_at: string
}

export interface TidyReview {
  items: TidyChat[]
  orphans: TidyOrphan[]
  /** How many chats are shown. */
  count: number
  /** How many qualified in total — larger than count when the list is capped. */
  total: number
  limit: number
  /** The idle window, as a Go duration string (e.g. "720h0m0s"). */
  review_after: string
  enabled: boolean
}

export interface TidyCleanupResult {
  kind: string
  id?: string
  path?: string
  removed: boolean
  error?: string
}

/**
 * How many chats are waiting to be reviewed, for the sidebar badge.
 *
 * Separate from fetchTidyReview because the full list measures directories on
 * disk; the badge is fetched on every app load and must not pay for that.
 */
export async function fetchTidyCount(): Promise<number> {
  const res = await fetch(`${BASE}/api/tidyup/count`)
  if (!res.ok) throw new Error(`Failed to load the review count: ${res.statusText}`)
  const data = await res.json()
  return data.enabled === true ? (data.count || 0) : 0
}

export async function fetchTidyReview(): Promise<TidyReview> {
  const res = await fetch(`${BASE}/api/tidyup`)
  if (!res.ok) throw new Error(`Failed to load the review list: ${res.statusText}`)
  const data = await res.json()
  return {
    items: data.items || [],
    orphans: data.orphans || [],
    count: data.count || 0,
    total: data.total || 0,
    limit: data.limit || 0,
    review_after: data.review_after || '',
    enabled: data.enabled === true,
  }
}

/**
 * Delete the selected chats and orphaned folders.
 *
 * The server reports per item rather than failing the batch, so one item it
 * refuses (a folder already gone, or one since claimed by a chat) does not
 * silently discard the rest of the user's selection.
 */
export async function cleanupTidyItems(
  items: Array<{ kind: 'chat'; id: string } | { kind: 'orphan'; path: string }>,
): Promise<{ results: TidyCleanupResult[]; removed: number }> {
  const res = await fetch(`${BASE}/api/tidyup/cleanup`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ items }),
  })
  if (!res.ok) throw new Error(`Cleanup failed: ${res.statusText}`)
  const data = await res.json()
  return { results: data.results || [], removed: data.removed || 0 }
}

/** "Keep for now": defer these chats until the snooze window elapses. */
export async function snoozeTidyChats(ids: string[]): Promise<number> {
  const res = await fetch(`${BASE}/api/tidyup/keep`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ ids }),
  })
  if (!res.ok) throw new Error(`Failed to defer: ${res.statusText}`)
  const data = await res.json()
  return data.snoozed || 0
}

// ── Setup guide and what's new ──
//
// What the two modals remember between page loads. "Closed" and "later" are
// for this start of Knowledge Worker Agent only.

export interface OnboardingState {
  guideHidden: boolean
  guideClosed: boolean
  whatsNewLater: boolean
  seenConnectors: string[]
  seenProviders: string[]
}

export async function fetchOnboarding(): Promise<OnboardingState> {
  const res = await fetch(`${BASE}/api/onboarding`)
  if (!res.ok) throw new Error(`Failed to load the setup state: ${res.statusText}`)
  return res.json()
}

async function postOnboarding(path: string, body: unknown = {}): Promise<OnboardingState> {
  const res = await fetch(`${BASE}/api/onboarding${path}`, {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(body),
  })
  if (!res.ok) throw new Error(`Failed to save the setup state: ${res.statusText}`)
  return res.json()
}

export function closeSetupGuide(hide: boolean): Promise<OnboardingState> {
  return postOnboarding('/guide', { hide })
}

export function remindWhatsNewLater(): Promise<OnboardingState> {
  return postOnboarding('/whats-new/later')
}

export function markOnboardingSeen(connectors: string[], providers: string[]): Promise<OnboardingState> {
  return postOnboarding('/seen', { connectors, providers })
}
