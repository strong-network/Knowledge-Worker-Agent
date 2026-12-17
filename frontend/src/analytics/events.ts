// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

// The events Knowledge Worker Agent sends to Pendo, every property they carry,
// and the views Pendo sees as pages. The product documentation's "Usage data"
// article lists the same: change both together.
//
// A property is a value from a fixed list, a count or a yes-or-no value, never
// text a person wrote or a name from their workspace. Provider, model and
// connector names go through the functions below, which keep only names that
// are Knowledge Worker Agent's own; a plain string doesn't type-check.

declare const vouched: unique symbol
/** A name one of the functions below vouched for. */
export type Vouched<K extends string> = string & { readonly [vouched]: K }

export type AgentKind = 'built_in' | 'central' | 'own'
export type TurnOutcome = 'done' | 'error' | 'stopped' | 'question'
export type SignIn = 'oauth' | 'entra' | 'api_key' | 'none'
export type SharedFileType = 'html' | 'markdown' | 'pdf' | 'image' | 'other'
export type ReminderChange = 'done' | 'snoozed' | 'edited' | 'deleted'
export type OutlookChoice = 'always' | 'ask' | 'never' | 'this_one' | 'not_this_one'
export type NoteAction = 'added' | 'edited' | 'forgotten' | 'undone' | 'accepted' | 'dismissed'
export type NoteOrigin = 'user' | 'asked' | 'agent'

export const DOCUMENT_TYPES = [
  'md', 'txt', 'html', 'pdf', 'docx', 'xlsx', 'pptx', 'csv', 'json', 'png', 'jpg', 'svg',
] as const
export type DocumentType = typeof DOCUMENT_TYPES[number] | 'other'

type NoProperties = Record<string, never>

export interface Events {
  chat_message_sent: {
    provider: Vouched<'provider'>
    model: Vouched<'model'>
    agent_kind: AgentKind
    attachments: number
    connectors_on: number
    in_project: boolean
    temporary_chat: boolean
    dictated: boolean
  }
  chat_turn_finished: { outcome: TurnOutcome; duration_s: number; tool_calls: number }
  connector_signed_in: { connector: Vouched<'connector'>; sign_in: SignIn }
  chat_shared: NoProperties
  file_shared: { file_type: SharedFileType }
  scheduled_task_created: NoProperties
  project_created: NoProperties
  agent_created: NoProperties
  document_opened: { file_type: DocumentType; popped_out: boolean }
  reminder_changed: { action: ReminderChange }
  reminder_outlook_chosen: { choice: OutlookChoice; from: 'chat' | 'today' }
  // age_days: how old the note was, so changes to new notes can be told apart.
  memory_note_changed: { action: NoteAction; origin: NoteOrigin; age_days: number }
  memory_switched: { on: boolean }
}

/** The views Pendo sees as pages: the main views, then the windows over them. */
export const VIEWS = [
  'today', 'chat', 'project', 'scheduled', 'artifacts', 'search',
  'new-chat', 'model-picker', 'stats', 'session-settings', 'mcp-servers', 'toolbox',
  'source-control', 'opencode-login', 'chatgpt-login', 'vertex-login', 'accounts',
  'folder-picker', 'github-repo', 'create-project', 'project-settings', 'summarize',
  'agent-builder', 'scheduled-task', 'tidy-up', 'diagnostics', 'disk-space', 'share',
  'artifact-share', 'setup-guide', 'whats-new', 'memory',
] as const

export function viewName(view: string | null | undefined): string {
  return view && (VIEWS as readonly string[]).includes(view) ? view : 'other'
}

type Provider = { id: string; builtin: boolean }

/**
 * A model's provider: its ID when Knowledge Worker Agent ships it, `central`
 * when central configuration declares it, `other` otherwise.
 */
export function providerValue(model: string, providers: Provider[]): Vouched<'provider'> {
  const id = model.split('/')[0]
  const p = providers.find(x => x.id === id)
  return (p ? (p.builtin ? p.id : 'central') : 'other') as Vouched<'provider'>
}

/** The model's ID when a built-in provider serves it; `custom` otherwise. */
export function modelValue(model: string, providers: Provider[]): Vouched<'model'> {
  const id = model.split('/')[0]
  const builtin = model.includes('/') && providers.some(x => x.id === id && x.builtin)
  return (builtin ? model : 'custom') as Vouched<'model'>
}

/**
 * A connector's name when it comes from Knowledge Worker Agent's own catalogue;
 * `central` when central configuration provides it, `custom` otherwise.
 */
export function connectorValue(s: { name: string; builtin?: boolean; provisioned?: boolean }): Vouched<'connector'> {
  return (s.builtin ? s.name.trim().toLowerCase() : s.provisioned ? 'central' : 'custom') as Vouched<'connector'>
}

export function signInKind(auth: string | undefined): SignIn {
  switch (auth) {
    case 'entra': return 'entra'
    case 'api-key': return 'api_key'
    case 'none': case 'local': return 'none'
    default: return 'oauth'
  }
}

function extension(path: string): string {
  const name = path.split('/').pop() || ''
  const dot = name.lastIndexOf('.')
  return dot > 0 ? name.slice(dot + 1).toLowerCase() : ''
}

export function sharedFileType(path: string): SharedFileType {
  const ext = extension(path)
  if (ext === 'html' || ext === 'htm') return 'html'
  if (ext === 'md' || ext === 'markdown') return 'markdown'
  if (ext === 'pdf') return 'pdf'
  if (['png', 'jpg', 'jpeg', 'gif', 'webp', 'svg'].includes(ext)) return 'image'
  return 'other'
}

/** Whole days since a server time; 0 when it can't be read. */
export function ageDays(at: string | undefined): number {
  const t = Date.parse(at || '')
  return Number.isNaN(t) ? 0 : Math.max(0, Math.floor((Date.now() - t) / 86_400_000))
}

export function noteOrigin(origin: string): NoteOrigin {
  return origin === 'user' || origin === 'asked' ? origin : 'agent'
}

export function documentType(path: string): DocumentType {
  const aliases: Record<string, string> = { htm: 'html', markdown: 'md', jpeg: 'jpg' }
  const ext = extension(path)
  const t = aliases[ext] || ext
  return (DOCUMENT_TYPES as readonly string[]).includes(t) ? t as DocumentType : 'other'
}
