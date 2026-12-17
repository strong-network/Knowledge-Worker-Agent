// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

// Loads Pendo for usage analytics, in the main page only. Only App.vue calls
// startAnalytics(): shared chats and the document window never load Pendo, and
// track() does nothing until Pendo is on. The server decides whether it's on
// (GET /api/analytics, off with KWA_PENDO=off) and supplies the IDs, which are
// hashes, never a name or an email address.
//
// Pendo is told to collect no content: no element text, no real page or link
// addresses, no screen recording or network logs, nothing in browser storage,
// and nothing authored in Pendo runs here. The page's title is fixed.

import { fetchAnalyticsConfig, type AnalyticsConfig } from '../api'
import { viewName, type Events } from './events'

/** The address Pendo sees: a fixed origin and the view's name. */
const ORIGIN = 'https://knowledge-worker-agent'
const STUBBED = ['initialize', 'identify', 'updateOptions', 'pageLoad', 'track', 'trackAgent'] as const
const MAX_PENDING = 50

type Pendo = { [K in typeof STUBBED[number]]: (...args: unknown[]) => void } & { _q?: unknown[] }

let state: 'idle' | 'starting' | 'on' | 'off' = 'idle'
let currentView: () => string = () => 'chat'
const pending: [keyof Events, object][] = []

/** Sends one of Knowledge Worker Agent's own events, when analytics is on. */
export function track<K extends keyof Events>(name: K, properties: Events[K]): void {
  if (state === 'on') sdk()?.track(name, properties)
  else if (state === 'starting' && pending.length < MAX_PENDING) pending.push([name, properties])
}

/** Asks the server, and loads Pendo if it's on. view names what's on screen. */
export async function startAnalytics(view: () => string): Promise<void> {
  if (state !== 'idle' || import.meta.env.DEV) return
  state = 'starting'
  currentView = view
  let config: AnalyticsConfig
  try {
    config = await fetchAnalyticsConfig()
  } catch {
    config = { enabled: false }
  }
  const { appId, host, visitor, account } = config
  if (!config.enabled || !appId || !host || !visitor || !account) {
    stop()
    return
  }
  const pendo = stub()
  const script = document.createElement('script')
  script.async = true
  script.src = `${host}/agent/static/${encodeURIComponent(appId)}/pendo.js`
  // Blocked by a network or an extension: nothing waits for it.
  script.onerror = stop
  document.head.appendChild(script)
  pendo.initialize(options(visitor, account))
  state = 'on'
  for (const [name, properties] of pending.splice(0)) pendo.track(name, properties)
}

function stop() {
  state = 'off'
  pending.length = 0
  const pendo = sdk()
  if (pendo?._q) pendo._q.length = 0
}

function sdk(): Pendo | undefined {
  return (window as unknown as { pendo?: Pendo }).pendo
}

// Pendo's install snippet: calls made before the script arrives are queued,
// and the script runs them once it loads.
function stub(): Pendo {
  const w = window as unknown as { pendo?: Pendo }
  const pendo = (w.pendo = w.pendo || ({} as Pendo))
  const queue = (pendo._q = pendo._q || [])
  for (const method of STUBBED) {
    pendo[method] = pendo[method] || ((...args: unknown[]) => {
      const call = [method, ...args]
      if (method === 'initialize') queue.unshift(call)
      else queue.push(call)
    })
  }
  return pendo
}

function pageUrl(): string {
  return `${ORIGIN}/${viewName(currentView())}`
}

function options(visitor: NonNullable<AnalyticsConfig['visitor']>, account: NonNullable<AnalyticsConfig['account']>) {
  return {
    visitor: { ...visitor },
    account: { ...account },
    excludeAllText: true,
    allowedText: [],
    disableCookies: true,
    disablePersistence: true,
    analytics: { excludeEvents: ['focus', 'change', 'submit'] },
    recording: { enabled: false, autoStart: false },
    networkLogs: { excludeRequestUrls: [/.*/] },
    guides: { disabled: true },
    disableDesigner: true,
    preventCodeInjection: true,
    disableFeedback: true,
    location: {
      // A function, which Pendo reads again as the view changes.
      setUrl: pageUrl,
      transforms: [
        { target: 'attribute', attr: 'href', action: 'Replace', data: `${ORIGIN}/link` },
        { attr: 'search', action: 'Clear' },
        { attr: 'hash', action: 'Clear' },
      ],
    },
  }
}
