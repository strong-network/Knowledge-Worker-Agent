# AGENTS.md

Guidance for coding agents and automated security scanners working in this repository.
Every command, path, and version below was verified against the repo at authoring time. If
something here ever drifts from the code, trust the code.

---

## 1. Project overview

**Knowledge Worker Agent**: a chat web app that runs the open-source
[opencode](https://github.com/anomalyco/opencode) agent inside a Citrix SecurSpaces workspace.
A Go HTTP server runs opencode for each chat turn, translates its output into events, and streams
them to a Vue 3 single-page app over Server-Sent Events (SSE).

- **Ships as:** one static Go binary (`knowledge-worker-agent`) with the built frontend embedded via
  `//go:embed`. No CGO, no shared libraries. The release image installs it as
  `/usr/bin/knowledge-worker-agent`.
- **Go module:** `github.com/strong-network/Knowledge-Worker-Agent`, **Go 1.27** (`go.mod`), with a
  toolchain floor of `go1.27.5`.
- **Direct Go dependencies:** `modernc.org/sqlite` (pure-Go SQLite), and for shared files
  `golang.org/x/net` (its HTML tokenizer, for the check) and `github.com/yuin/goldmark` (Markdown);
  everything else is the standard library. `NOTICE` lists what the binary contains.
- **Version:** the binary reports `<VERSION file>-<short git SHA>` (for example `1.2.0-a1b2c3d`),
  injected at build time (`-X main.version`); surfaced via `GET /api/version` (`app` field) and
  shown in the Settings menu. `frontend/package.json` stays at `1.0.0`.
- **Runtime prerequisite:** opencode. If it's missing, the server starts anyway and installs the
  pinned release in the background (see §4).
- **Documentation:** on docs.citrix.com, linked from `README.md`. This repository keeps no copy.
- **Licence:** Apache-2.0 (`LICENSE`). Source files carry a copyright and SPDX header.

---

## 2. Repository map

Single-module repo; **all paths are relative to the repository root**, which holds `go.mod` and the
whole product.

| Path | What it is | Notes |
|------|-----------|-------|
| `cmd/server/` | Main entry point: `main.go` (route registration, bootstrap, model discovery), `health.go` (probe subcommand) | Embeds `cmd/server/html/` |
| `cmd/server/html/` | **Generated** — Vite build output of the frontend | Do not hand-edit (see §9) |
| `internal/defaults/` | Embedded bundles installed at startup into `~/.config/opencode`, in **every** workspace (not gated on `KWA_CENTRAL_CONFIG`): `skills/` (the pdf/docx/pptx/xlsx document skills — the capability floor for reading an attached file — and `reports-and-dashboards`, which teaches the agent to build reports and dashboards that the preview and shared files can show as written; a copy central configuration assigns under the same name hides it), platform-owned: always overwritten, never manifest-tracked. `plugin/` holds the opencode 1.x plugins earlier releases installed, embedded only so `RemovePlugins` can recognise and remove our copies. The old content bundle (agents, product context, `AGENTS.md`, product-specific skills) is **retired**: central configuration provides that now, and `RetireLegacyDefaults` removes it from workspaces that already have it, preserving user-edited files | `//go:embed all:skills` + `all:plugin` (only for removing the 1.x plugins) |
| `internal/mcp/` | MCP server management: the `mcp` block of opencode's `opencode.json`. opencode handles MCP OAuth itself (`internal/mcpauth` drives its commands) | **Security-relevant**: tokens, external IdPs |
| `internal/chat/` | Chat backend lifecycle (`RunStream`), opencode JSONL parser (`ParseOpencodeJSONL`), process registry, stream buffering | **Security-relevant**: process exec |
| `internal/opencodev2/` | opencode: detects the installed major version, runs the one `opencode serve` every opencode command goes to (loopback, random password), and calls its API | **Security-relevant**: process exec, local API password |
| `internal/opencodeinstaller/`, `internal/opencodeembed/` | Installs the pinned opencode release, verified by SHA-256; the release binary embeds a fallback copy | **Security-relevant**: supply chain |
| `internal/opencodeauth/`, `internal/vertexauth/`, `internal/providers/` | Model provider sign-in (GitHub Copilot device flow, ChatGPT, Google Cloud), API keys (OpenAI, Anthropic, providers the configuration declares), and which providers and preset models the workspace offers | **Security-relevant**: credentials, written to opencode's credential store |
| `internal/oidc/` | OpenID Connect sign-in to a provider the configuration declares with `kwa.auth.type` `oidc` (authorization code with PKCE, pasted callback address), token renewal, and the loopback proxy that adds the user's token to opencode's requests | **Security-relevant**: refresh tokens, a listener on `127.0.0.1` |
| `internal/sessions/` | Session & chat HTTP handlers, SSE dispatch loop, prompt queue, answer forwarding, and temporary chats: a once-a-minute sweeper deletes one 24 hours after its last message, unless a turn is running | **Security-relevant**: deletes chats, through `workdirs` |
| `internal/files/` | File-manager handlers: browse/view/save/upload/download/rename/move/duplicate/delete | **Security-relevant**: filesystem access |
| `internal/diagnostics/` | Settings → Diagnostics: `GET /api/diagnostics` (versions, status, central configuration and its last run, hidden and kept items, providers, connectors, memory and reminders in counts (`CollectAssistant`, set in `cmd/server/assistant.go`), settings), `/disk` and `/log` (the ends of the server's and opencode's logs), and `POST /api/diagnostics/refresh-config`, which re-applies the central configuration in the background, one refresh at a time | **Security-relevant**: reads logs and settings; everything returned goes through `Redact` |
| `internal/workdirs/` | The only gate for deleting chat folders: session delete, tidy-up and sweeps all go through it | **Security-relevant**: deletes files |
| `internal/git/` | Git status/changes/pull/push/commit/clone over a client-supplied path | **Security-relevant**: exec `git` |
| `internal/mcpauth/` | Drives opencode's MCP OAuth command (`opencode mcp auth`); status and sign-out go through opencode's server API. A Microsoft server answers a call it refuses (a Conditional Access claims challenge) with a 401, which opencode reports as "Issuer mismatch in authorization server metadata": `RefusedCall` says why on the chat's failed tool row (`chat.MicrosoftRefusal`, the `hint` of its `tool_done` frame), and `ModelInstructions` tells the model while a connector uses KWA's Microsoft sign-in | **Security-relevant**: external identity providers |
| `internal/entra/` | Sign-in to connectors protected by Microsoft Entra ID, which opencode can't do (2.x rejects Entra's `{tenantid}` issuer; Entra has no dynamic client registration). `mcpauth` runs it instead of `opencode mcp auth` when a connector's protected-resource metadata names Entra: authorization code with PKCE at the tenant's own address, with the app in `KWA_ENTRA_CLIENT_ID` and `KWA_ENTRA_TENANT_ID`, or the one a connector artifact names (`kwa.auth.type: "entra"`, `clientId`, `tenant`; `mcp.EntraApp`). It asks for the scopes the metadata publishes, or for the entry's `oauth.scope` when it sets one (`mcp.OAuthScope`), with `offline_access`. The connector list carries the account, a refused refresh and how many connectors share the sign-in (`microsoft`), and the app's group (`group`: its ID and its sign-in's account), which the connectors list shows as one entry, Microsoft 365, switched with `PUT /api/mcp/enabled`. One sign-in per app (client ID and tenant): KWA keeps one refresh token and an access token per connector in `.system/entra/apps/<client>_<tenant>.json`. Signing in to one connector redeems the refresh token for the others of the app that are on (`Peers`); a connector turned on later joins, and one turned off leaves and its token leaves opencode (`mcp.SetEnabledHook`), and signing out signs out all of them (`mcpauth.Logout`), after any renewal in progress has handed its tokens over. A permission an administrator hasn't granted (AADSTS65001 and the like, `NotGranted`), or any refusal while a connector joins, fails that connector only, and is tried again every 15 minutes; a refused refresh token fails the sign-in. When Microsoft doesn't answer, it's tried again at the next tick. KWA refreshes before expiry (after a running turn, while it can), and hands opencode only the access token (`opencodev2.SetCredential`), which makes it reconnect the connector. Per-connector records of earlier releases move to the per-app file at first use | **Security-relevant**: tokens, external identity providers |
| `internal/connectoraccess/` | What the agent can do with a connector KWA holds the sign-in for: lists its tools over MCP with KWA's own access token (cached in `.system/connector-tools/`, no redirects followed), classifies each as a read or a change (the artifact's `kwa.access` `reads`/`writes`, then the server's `readOnlyHint`, otherwise a change), and keeps each connector's setting (Read-only, Read and write or chosen tools) in `.system/connector-access.json`; a saved setting stays in force while the connector is out of its sign-in. The default is Read-only for a connector with `kwa.access`, unless it says `default: "write"`; `max: "read"` caps it. Enforced twice in opencode's configuration (`opencodev2.ConnectorRules`): permission rules hide the refused tools, and `tool.use` policies refuse them even for an agent whose own permissions allow every tool. A change reloads opencode, and so does a new token when the rules opencode has are out of date. `GET`/`PUT /api/mcp/servers/{name}/access`, `GET /api/mcp/access`; `Hint` says where to change it for a refused call (`internal/chat/codemode.go`). `CallTool` calls a connector's tool with KWA's own token, for work KWA does itself (reminders in Outlook, the user's Microsoft profile); `Microsoft` finds the connector for one of Microsoft's agent servers by its address, turned on and signed in; `Capped` honors `max: "read"` for that too | **Security-relevant**: decides which tools the agent can call, uses tokens |
| `internal/skilltokens/` | Tokens skills ask for: declared in a SKILL.md's front matter (`metadata.kwa-token`), saved from Accounts (`/api/skill-tokens`, values never returned), kept in `.system/skill-tokens.json` and given to opencode's processes as environment variables. On 2.x a change restarts the server once no turn is running (`cmd/server/skilltokens.go`) | **Security-relevant**: credentials the agent uses as the user |
| `internal/materializer/` | Central configuration: at startup and on a refresh from Diagnostics, clones or reads the configuration repository and writes the project's agents, skills, context, connectors, providers and vocabularies into a platform-owned opencode config folder, built beside the current one and swapped in | **Security-relevant**: exec `git`, writes config |
| `internal/workspaceapps/` | Chat sharing and the update notice: client for the workspace sidecar's routes that act as the owner (`/var/strong-network/socks/sidecar-ipc`): Workspace Apps, project members and the owner's unread notifications. Calls carry the owner's platform token, read per request from the `cloud_editor_user_token` header the platform proxy injects; `GET /api/share/platform` is a read-only probe of that path | **Security-relevant**: handles the owner's platform credential — never store, log or return it |
| `internal/workspaceupdate/` | The workspace update notice: `GET /api/workspace/update` reads the owner's unread notifications through the sidecar (`workspaceapps.UnseenNotifications`, with the request's token) and returns the newest `NEW_IMAGE_VERSION_AVAILABLE` for this workspace, with a link to the project's page in the SecurSpaces console (`https://<STRONG_NETWORK_DOMAIN>/project/<projectId>`), where the workspace's card offers Update. The platform keeps a notification after the update, so one older than the first start of the running version (`.system/workspace-update.json`), or naming that version, counts as done; `POST /api/workspace/update/dismiss` hides one for good. Never marks a notification read. `KWA_UPDATE_NOTICE=off` turns it off. The banner is `WorkspaceUpdateBanner.vue`, in `App.vue` only | **Security-relevant**: handles the owner's platform credential, through `workspaceapps` |
| `internal/guest/` | Chat sharing: the guest surface — a **separate listener** (`127.0.0.1:8766`) with its own mux, reached by coworkers through the Workspace App. Only its own routes exist; every session route 404s unless the chat is shared; POSTs require `Origin` to equal the share URL's origin; turn frames pass an allow-list (`Frame`). With the owner's per-share toggle on, guests also reach the chat's folder through `os.Root` — no delete/rename/move, hidden paths refused, home folder never — and guest prompts have a per-chat budget | **Security-relevant**: exposed beyond the owner. Must never import `internal/workspaceapps` or read the owner token (a test enforces this) |
| `internal/fileshare/` | Sharing one file from a chat (an "artifact" in the UI): each shared file gets a port of its own from `KWA_ARTIFACT_PORTS` (default `8770-8799`) and a Workspace App on it, shared with the people the owner chose. Owner routes `/api/artifacts`; platform calls carry the owner's token, read per request. Sharing refuses an HTML or Markdown file that isn't self-contained (`internal/fileshare/check`: what it loads from the internet or from other files, as advice for the owner; the viewer's content policy is the boundary). A shared file follows renames and moves in the owner's file routes, and stops being shared before a delete, through hooks in `internal/files` (`AfterRename`, `BeforeDelete`) set in `main.go`. With `KWA_ARTIFACT_PORTS=off`, no shared file is served at startup; each is kept, shows as turned off, and is served again once sharing is back on. A file that isn't self-contained can be fixed in the background (`/api/artifacts/fixes`): a temporary chat, in a folder of its own, works on a copy of the file and the files it loads; the fixed file replaces the original only if it passes the check and the original hasn't changed meanwhile, and the original is kept in `.system/artifact-backups`. A fix still running when the server stops is marked failed at the next start. Preview links (`POST /api/files/preview-link`) run an HTML file's scripts on the preview listener, published by an app named `Knowledge Worker Agent preview` on `KWA_PREVIEW_PORT` (default `8769`) with nobody in its audience, created on first use. `GET /api/artifacts/can-share?folder=&file=` tells the agent whether files in a chat's folder can be shared (sharing on, the nearest chat folder not only a temporary chat's) and what the check finds in a file there; the reports-and-dashboards skill asks it through `KWA_URL`, which `main.go` exports to child processes. `internal/fileshare/check/skill_test.go` fails when the check gains a rule the skill doesn't name | **Security-relevant**: handles the owner's platform credential and decides what is published |
| `internal/fileshare/viewer/` | What coworkers reach for a shared file: one listener per shared file on `127.0.0.1:<port>`, GET only, serving that one file and a small viewer page. The file is read through `os.Root` in its chat's folder (no hidden paths; HTML, Markdown, PDF and images up to 25 MB); HTML runs under a policy that refuses every load and connection, sandboxed without the page's origin, with a short script put first (`links.go`) that opens links to web pages in a new tab: followed in the frame, the viewer page refuses them. Downloads are the file as written. Markdown is rendered on the server (`internal/fileshare/markdown`: goldmark, GitHub flavour) without the HTML written into it, and served under the same policy with no scripts. Also the owner's preview listener: an HTML file the owner opens in the app, served only by a link made for it (one hour, in memory) and framed by the app | **Security-relevant**: exposed beyond the owner. Must never import `internal/workspaceapps` or read the owner token (a test enforces this) |
| `internal/obsidianinstaller/` | Installs the Obsidian MCP server via `npm install -g obsidian-mcp@<PinnedVersion>` | **Security-relevant**: supply chain |
| `internal/office/` | Previews PowerPoint, Word and Excel files as PDF (`/api/files/office-preview`), converted by LibreOffice one at a time from a copy of the file and cached by the file's size and time; installs a pinned LibreOffice under `.system/libreoffice` on request (`/api/office/install`), where it survives a workspace restart | **Security-relevant**: process exec on files the agent wrote, supply chain |
| `internal/voice/` | Dictation: `/api/voice/dictations` routes (owner listener only), audio held in memory, and the `whisper-server` engine it runs on loopback from a fresh `0700` directory with none of Knowledge Worker Agent's environment, tied to Knowledge Worker Agent's lifetime (`Pdeathsig`) and force-stopped when stuck. Reads the centrally assigned `vocabulary` artifacts for the engine's hint and corrections | **Security-relevant**: process exec, audio. Never log or persist audio or transcripts; the engine loads CPU code from its working directory, so that directory must stay private and empty |
| `internal/config/` | Env-var config (`Init`), `SessionConfig`, `BuildOpencodeArgs`, agent discovery | Maps session config → opencode CLI flags |
| `internal/db/` | SQLite persistence (sessions, messages, stats), idempotent migrations, FTS5 message index (`fts.go`) and the read-only retrieval queries (`recall.go`) | Parameterized queries only |
| `internal/recall/` | Cross-session retrieval: `GET /api/recall/{sessions,search,read}`. SELECT-only | Shapes here are the durable contract, not the tables |
| `internal/analytics/` | Usage analytics: `GET /api/analytics` (owner's listener only) says whether the main page loads Pendo (`KWA_PENDO`, on by default; `KWA_PENDO_APP_ID`, `KWA_PENDO_HOST`) and with which IDs: the workspace hash usage reporting uses, a SHA-256 of the owner's email, and the platform's domain as the account; off the platform, a random installation ID. Never returns a name or an email address. Its tests also read `frontend/src`: only `App.vue` starts analytics, only `frontend/src/analytics/` touches Pendo, and only the document window and shared chats set the page title | **Security-relevant**: third-party script in the owner's page; what leaves the workspace |
| `internal/mcprecall/` | The `recall` MCP server (**Memory and past chats** in Connectors): JSON-RPC 2.0 over stdio (newline-delimited), bridged to the recall, reminder and memory endpoints over loopback HTTP. Holds no DB handle; issues GETs, and POSTs only to `/api/reminders`, `/api/reminders/{id}/update`, `/api/memory` and `/api/memory/{id}/forget` (with the folder it runs in, which names the chat) | Registered **enabled** (first-party); see `cmd/server/mcprecall.go` |
| `internal/reminders/` | Reminders the user asks the agent for: data with a time, a time zone and a state (`pending`, `due`, `snoozed`, `done`, `cancelled`), added and changed by the recall server's `reminder_*` tools and by Today, marked due by a minute tick, repeated daily, on weekdays or weekly with `scheduledtasks.NextRun`. The owner's time zone is the browser's (`PUT /api/time-zone`); zones are embedded (`time/tzdata`). `Block` is the first-turn block with the local date and time and the reminders due today, which `internal/memory` sends. Scheduled runs can't add or change reminders (session rules). `outlook.go` puts a reminder in the user's Outlook calendar when they choose (the chat's Reminder set row; Always, Ask each time or Never on Today): KWA itself calls Microsoft's Outlook Calendar server (`mcp_CalendarTools` on `agent365.svc.cloud.microsoft`, found by its address, turned on, signed in and not capped at reading) through `connectoraccess.CallTool`, never the agent, and creates a 15-minute private event at the remind time with no Teams link, moves it with the reminder, and deletes it when the reminder is done or deleted before then. It touches only events it made, keeps an event that has started, and stops for a reminder whose event the user deleted in Outlook. Calls are one at a time; a failed one is said on the reminder and retried by the tick after 5 minutes | Routes on the owner's listener only. **Security-relevant**: writes to the user's calendar with their token |
| `internal/memory/` | Notes about the user: preferences and facts, decisions and activities, with an origin (`user`, `asked`, `agent`) set by the route, never by model text, a state, and a scope: `about` (a preference or fact every chat gets, the profile; none means about) or `topic` (one that comes up when a message matches its triggers; decisions and activities always). Activities expire after 30 days, and any note marked as dating after 90. A note can be `internal`: marked so where it comes into a chat, with a rule to keep it out of anything for people outside the company, and never in a shared chat. The agent keeps one when asked (`memory_remember`); the user adds, edits and forgets them on the Memory page. A background job (`extract.go`) reads chats idle for 10 minutes, past the last message it read (`chat_context.read_to`; `db.MarkMemoryRead` marks every message read at first start and while memory is off, so neither earlier chats nor what was said while it was off are read), with the small model as `opencodev2.NoteAgent`: the owner's messages only, never a reply, a guest's message, a temporary chat or a scheduled run. The prompt lists the user's skills (`chat.ListSkills`) and the notes so far, and leads with the tests a note must pass. Fixed code checks its answer (the kinds, a scope for a preference or fact, triggers for a note by topic, the secret filter, a cap of 400 notes) and keeps at most 2 changes a read, 3 a chat and 10 in all a day (`db.CountLearned`; with none left, the chat is marked read without a call). A new note about the user, or a change to the user's own note, becomes a proposal for them to accept (a change to a proposal still waiting takes its place), and the other changes go into a 30-day history with Undo. Deleting a chat can forget what was learned there (`?memory=forget`). `learn.go` learns from past chats once, when the user starts it (`POST /api/memory/learn`): the owner's messages of the last 30 days within each chat's `read_to` with no `turn_tools` record (from before memory read chats, so never what the background job reads), least recently used chat first, in pieces of 8,000 characters, preferences, facts and decisions only, dated by their chat, at most 3 a chat and 30 in all, then up to 3 recurring responsibilities proposed from the names of the chats of the last 30 days (`learnResponsibilities`), as one history batch that Undo takes back at once, apart from proposals the user accepted. `microsoft.go` reads the user's job title, department and manager from Microsoft's People server (`mcp_MeServer`) with KWA's own token (`connectoraccess.Microsoft`, `CallTool`) while that connector is on, memory is on and the user's switch is on, once a day; they come with the profile notes, not in a shared chat. Every write passes a secret filter (`diagnostics.Redact`'s patterns). `TurnContext` (`chat.TurnContext`) loads them a little at a time: the first-turn block and the profile on a chat's first turn and after a compaction (`opencodev2.LatestCompaction`), the profile again when it changes or every 15 turns, and up to 3 notes whose triggers match the message, once each (`match.go`: triggers are words or short phrases; a word matches with a common ending or, from 6 letters, inside a compound; a phrase in a row; a trigger in more than 1 in 10 of the owner's messages of the last 30 days counts half, so it needs a second); in a shared chat the preferences about the user only, on a guest's turn nothing. Proposals are never loaded. `chat_context` records what each chat got. `KWA_MEMORY` (administrator) and the user's switch turn it off: neither adds nor uses notes, and `Setup` hides the memory tools in opencode's configuration | Routes on the owner's listener only |
| `frontend/` | Vue 3 + TypeScript + Pinia SPA (Vite). About 60 `.vue` and 40 `.ts` files | Builds into `cmd/server/html/` |
| `examples/config-repo/` | Example central configuration repository | `internal/materializer` tests read it |
| `examples/docker-tailscale/` | Guide to trying the release image out in Docker behind Tailscale Funnel | |
| `Assets/` | The robot icon (SVG, and 192 and 512 px PNGs), for documentation and other uses outside the app | Copies of the app's icons in `frontend/public/`: change both together |
| `Makefile`, `Dockerfile.release`, `.github/` | Build tooling, the release image, CI | |

The other packages hold features with no special exposure: `agents` and `agentbuilder` (the
user's own agents), `chatfolders` (the chat list's folders; a chat is in Starred, one folder or
Recent), `connectors` (which connectors are on per chat), `daynotes` and `titler`
(background summaries and chat titles), `durable` (the workspace folder convention),
`projects`, `savedprompts`, `scheduledtasks`, `sharing` (the owner's side of chat sharing),
`tidyup` (abandoned chat folders), and `workspaceheartbeat` (keep-alive reports to the platform).

Most security-relevant directories: `internal/files`, `internal/workdirs`, `internal/git`,
`internal/chat`, `internal/mcp`, `internal/guest`, `internal/fileshare`, `internal/opencodeinstaller`, `internal/voice`.

---

## 3. Build / test / lint / codegen

All commands run from **the repository root**. Verified against `Makefile`, `Dockerfile.release`,
`frontend/vite.config.ts`, and `frontend/package.json`.

```bash
# Build: builds frontend first, then a static linux/amd64 binary → build/knowledge-worker-agent
make build
# under the hood: cd frontend && npm ci --silent --no-audit --no-fund   (only when the
#                   lockfile changed) && npx vite build
#                 CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -ldflags "-s -w -X main.version=…" \
#                   -trimpath -o build/knowledge-worker-agent ./cmd/server

# Frontend only → output to cmd/server/html/
make frontend                      # npm ci (only if lockfile changed) && npx vite build  (no type-check)
cd frontend && npm run build       # vue-tsc --noEmit && vite build      (type-checks first)
cd frontend && npm run dev         # Vite dev server on :5173, proxies /api → :8765

# Tests (pure Go; NO external services required — see §7)
make test                          # go test ./... -v -count=1
make test-short                    # go test ./... -count=1

# Single package:
go test ./internal/db/ -count=1
# Single test by name:
go test ./internal/chat/ -run TestParseOpencodeJSONL -v

# Lint (this is the entire lint surface — no golangci-lint, no eslint)
make lint                          # go vet ./...

# Run / package
make run                           # executes ./build/knowledge-worker-agent (no rebuild)
make build-and-run
make release                       # docker build -f Dockerfile.release → chat:<VERSION> (RELEASE_IMAGE= renames)
make clean                         # rm -rf build/ && go clean -cache -testcache

# Everything CI runs, in CI's order
make ci
```

**Codegen:** none. There is no protobuf, OpenAPI, or other generated source. The only "generated"
artifact is the Vite build output under `cmd/server/html/` (see §9).

**Frontend type-checking** happens via `vue-tsc --noEmit` inside `npm run build`. Note `make
frontend` / `make build` use `npx vite build` directly and therefore **skip** the type-check —
run `cd frontend && npm run build` (or `npx vue-tsc --noEmit`) to type-check.

**CI is the gate, and it is stricter than `make`.** `.github/workflows/ci.yml` runs `make ci` on
every pull request: frontend `npm ci` + `npm run build` (so it **does** type-check), then
`go vet ./...`, `go build ./...`, `go test ./... -count=1` and `govulncheck ./...`. A type error `make build` happily
skips will still fail the PR, so type-check locally before pushing frontend changes. CI does
not pass `-race`.

---

## 4. Architecture & runtime topology

Single process, plus child processes:

```
Browser (Vue SPA)  ──HTTP/SSE──>  Go server (cmd/server, 127.0.0.1:8765 and [::1]:8765)
                                      │
                                      ├─ runs: opencode serve                (one; every opencode command goes to it)
                                      ├─ spawns: opencode run --format json …  (per chat turn, message on stdin)
                                      ├─ spawns: opencode auth / models / mcp …  (sign-in, models, MCP OAuth)
                                      ├─ spawns: git <verb> …                (source control, cwd = client path)
                                      ├─ spawns: npm install …               (Obsidian MCP install, startup)
                                      ├─ spawns: whisper-server …            (dictation engine, loopback only)
                                      ├─ reads/writes: SQLite DB             (modernc.org/sqlite, WAL)
                                      └─ HTTP out: github.com / npm / model providers / MCP servers
Browser (main page only) ──> Pendo (usage analytics; off with KWA_PENDO=off)
Coworkers ──Workspace App──> guest listener (127.0.0.1:8766), shared chats only
Coworkers ──Workspace App──> shared-file listeners (127.0.0.1:8770-8799), one file each
Owner ──────Workspace App──> preview listener (127.0.0.1:8769), HTML files by one-hour link
```

- **Startup is non-blocking.** `main()` starts the HTTP listener immediately, then a background
  `bootstrap()` goroutine installs or verifies opencode, installs the Obsidian MCP and the bundled
  skills, applies central configuration, registers default MCP servers, and discovers
  models. Chat endpoints return **503** (via `requireOpencodeReady`) until opencode is verified.
- **Chat turn:** `POST /api/chat` → `sessions.HandleChat` → `chat.RunStream` runs
  `opencode run` in the session's folder, reads stdout line by line, parses each line with
  `chat.ParseOpencodeJSONL` into typed `Event`s, and fans them to the browser as SSE frames
  (`chunk`, `tool_call`, `tool_done`, `question`, `usage`, `error`, `done`, …). The opencode
  session ID is stored, so follow-ups pass `--session`. Nothing asks before the agent acts:
  `opencode run` refuses what a permission would ask about, and the chat shows a blocked tool.
- **opencode 2.x** (`internal/opencodev2`) is the only version KWA runs. The installer puts the
  pinned release (`opencodeinstaller.PinnedVersion`, from npm, SHA-256 per target) in a `v2`
  folder of the install folder; `KWA_OPENCODE_BIN` overrides, and a binary older than 2.x
  (`opencodev2.Detect` reads `--version`) leaves chat unavailable. Bootstrap starts one
  `opencode serve` and waits until its connectors have connected; every opencode command then
  runs with `--server <url>` and the password in `OPENCODE_PASSWORD` (`opencodev2.Command`), or
  `--standalone` when the server won't start. A private server per command would connect the
  connectors mid-turn, and opencode then adds a reminder about their tools that the model
  answers in its reply. Turns use `opencode run --format json` (`config.BuildOpencodeArgs`: the
  folder is the working directory, `model#variant`, `--auto` for Yolo). Stopping a turn also
  interrupts it on the server, which would otherwise carry on, and gives `opencode run` a SIGTERM
  (SIGKILL after `killGrace`), so it cancels the background jobs the turn waits for. Skills come
  from `GET /api/skill`.
  - **Configuration** (`internal/opencodev2/config.go`): opencode reads `OPENCODE_CONFIG_DIR`
    *instead of* the global configuration, where 1.x layered it on top. So the platform
    folder is handed over as one document, `OPENCODE_CONFIG=<folder>/opencode.kwa-v2.json`,
    which opencode layers over the global configuration: the folder's `opencode.json`, its skills
    folder named in `skills`, its agents written into `agent`, the user's connector switches
    (opencode ignores the global entries that hold only `enabled`), `experimental.todo` (the plan
    display), `external_directory: ask` (as 1.x did), `automations: false` (they would run
    prompts in opencode's server, outside any chat), `skill.use` deny policies for the built-in
    `browser` (drives opencode's desktop app) and `report` (files an opencode issue) skills
    unless the platform sets its own, the hidden `kwa-text` agent day notes
    run as, and `kwa-instructions.md` beside it, added to `instructions` after the platform's,
    when KWA has something to tell the model (`opencodev2.Instructions`; opencode puts it in the
    system prompt, so it doesn't add to every message). KWA rewrites it at every server start and before `opencode reload`, which runs when
    a connector, agent or the central configuration changes (`chat.ReloadServerAgents`).
  - **Turns:** `opencodev2.Command` puts a `run`'s message (the argument after `--`) on
    stdin, which opencode reads as it is: 2.2.5 quotes message arguments that contain a space and
    counts those after `--` twice. opencode commands get no `PWD`, because opencode before 2.4.3
    takes its folder from `PWD` before the working directory, and get
    `OPENCODE_DISABLE_CLAUDE_CODE_PROMPT=1` unless the environment sets it, because opencode
    from 2.3 follows `CLAUDE.md` files. opencode connects connectors per folder, so
    before a turn `opencodev2.WarmFolder` waits for the chat folder's (a new folder's list starts
    empty); a turn that starts first gets a mid-turn note about the tool catalog, which small
    models answer. Titles and day notes share one scratch folder (`opencodev2.ScratchDir`),
    because opencode keeps a folder's connectors for an hour. Connector tools run through Code
    Mode: the model runs a program with the `execute` tool, and `chat/codemode.go` turns each
    call the program made into a row named as on 1.x (`<server>_<tool>`), so the connectors bar
    attributes it; a successful `search` of the catalog gets no row. The program can make HTTP requests but can't read files, so
    `config.CodeModeInstruction` tells the model, every turn, to fetch a file from
    `GET /api/files/raw` (home-folder limit applies) rather than start a web server to serve it.
    `opencode run` cancels the question tool's questions and tells the model to assume answers,
    so the turn stops at them instead (`chat/questions.go`): the reply lists them, a `question`
    frame carries them to the question card, the answers go out as the next message, and
    `WaitingOnOwner` holds until then. `config.QuestionsInstruction` tells the model each turn
    that asking works this way, and when to ask. A scheduled run's turn is `Unattended` (never
    saved): told not to ask, it isn't stopped at a question either. Before it ends,
    `opencode run` waits for the background jobs its turn started (shell commands, subagents) and
    lets the model answer their results: its `background_wait` event becomes a frame the chat
    shows as waiting, and the answer a new paragraph. A turn waits `chatWaitLimit` in all (an
    hour; a scheduled run's turn `backgroundWaitLimit`, 20 minutes), then cancels the jobs
    (`chat/background.go`). Copied
    `<system-reminder>` blocks are removed from replies. 2.x renamed `bash` to `shell` and `task`
    to `subagent`; agents' 1.x permission names still apply.
  - **Credentials** (`internal/opencodev2/credentials.go`): opencode keeps them in its database,
    so the Copilot sign-in, API keys and their sign-outs go through `/api/credential`, and
    connector status and sign-out through `/api/mcp`. `opencode mcp auth` still runs over a PTY;
    its callback listens on a loopback port named in the URL's `redirect_uri`. Vertex needs
    nothing of its own: opencode reads the environment and gcloud credentials.
  - **Models:** `opencode models` has no `--verbose`, so the Vertex model check reads
    `/api/model` (`opencodeauth.modelDetailsV2`, which names opencode's client packages by the
    AI SDK package of the same API). opencode fails a turn whose model lacks the reasoning level
    asked for, so a turn drops a level the model doesn't list (`opencodev2.HasVariant`).
    After `opencodev2.Stop` (shutdown) nothing starts the server again: a late request would
    leave one running after KWA.
  - **What 1.x left:** earlier releases installed two opencode 1.x plugins, which opencode can't
    load and whose work it does itself: it replaces an attachment the model can't take with a
    notice, and leaves blank text out of requests. Bootstrap removes our unchanged copies
    (`defaults.RemovePlugins`), and deletes the copy of opencode's database kept for going back
    to 1.x, `.system/opencode-db-before-2.x.db` (`opencodev2.RemoveLeftovers`).
- **Persistence:** SQLite at `~/Knowledge_Worker_Agent/.system/knowledge-worker-agent.db`
  (`layout.Database`; `KWA_HOME` moves the folder), single open connection, WAL mode,
  `foreign_keys=ON`. On startup, before migrations run, the server writes a `VACUUM INTO`
  snapshot to `.system/backups/` (`layout.Backups`) and keeps the newest 5, at most one per
  24h (`internal/db/snapshot.go`). Snapshots sit on the same volume: they protect against a bad
  migration or an accidental delete, not against loss of the workspace.
- **One folder:** everything lives under `KWA_HOME` (`internal/layout`). Releases up to 2.1
  moved the files there from their old places, once; this one doesn't. A workspace whose files
  are still at the old places (`migration.Unmoved`: no completion record in
  `.system/migration/`, and a database at an old place or a move that didn't finish) stops
  before anything opens them, and every page says why (`serveUnmoved`). A new workspace gets
  the completion record (`migration.MarkNew`). `migration.Prune` still deletes the copies of
  earlier moves after 30 days, and `migration.StrayDatabase` notices a database an older release
  has written at the old place since.

---

## 5. SECURITY-RELEVANT CONTEXT (read this, scanner)

This is a **single-user, single-tenant workspace tool** intended to run inside one developer's
isolated cloud workspace/container and drive an AI agent on that user's behalf. Several behaviors
that look dangerous in a multi-tenant web app are **intentional** here. Prioritize findings that
show **untrusted input reaching a sink along a reachable path**, and flag **deviations** from the
patterns documented here rather than the documented patterns themselves.

### Trust boundaries
- **Browser → HTTP API (primary boundary).** The browser is the untrusted side. **There is no
  authentication, authorization or session on the HTTP API.** Every `/api/*` route is reachable
  by anyone who can reach the listening port. The server listens on `127.0.0.1:8765` and
  `[::1]:8765` by default (`KWA_HOST=localhost`), where the platform connects. The security model
  assumes the port is reachable **only** by the single owning user (network isolation provided by
  the surrounding workspace platform), not by the open internet. One thing guards against the
  owner's own browser: `refuseCrossOrigin` (`cmd/server/guard.go`, Go's
  `http.CrossOriginProtection`) refuses any request but GET, HEAD and OPTIONS that a browser sends
  from another origin, by `Sec-Fetch-Site` or `Origin` against `Host`, so a page elsewhere can't
  act through it. `requireOpencodeReady` gates *readiness*, not identity.
- **Coworkers → guest listener.** Chat sharing adds a second, separate listener on
  `127.0.0.1:8766` (`internal/guest`), which the platform's Workspace App exposes to coworkers
  the owner picked. It serves shared chats only and requires a matching `Origin` on writes.
  A guest's prompt runs the owner's agent, with the owner's tools; it's labelled, not
  restricted. One exception: while a chat is shared, its opencode session denies the recall
  server's tools (`recall_*`) on every turn, the owner's too (`chat/sessionrules.go`). Session
  rules are checked after the agent's own and inherited by subagents and forks; a shared chat
  without a session gets one, created or forked with the rule, and a turn whose rule can't be
  set doesn't run.
- **Coworkers → shared-file listeners.** Sharing a single file adds a listener per shared file
  (`internal/fileshare/viewer`), each on its own port and Workspace App, so each file has its own
  audience, enforced by the platform proxy. A listener serves its one file and nothing else, GET
  only; the file can't load or send anything (its content policy is the boundary, not the check
  that runs before sharing).
- **Owner → preview listener.** An HTML file the owner opens in the app runs its scripts on a
  listener of its own (`internal/fileshare/viewer`, `127.0.0.1:8769`), never on the app's origin,
  where a script could reach the owner's API. Its Workspace App has nobody in its audience, and it
  serves a file only through a link made for it (random, one hour, in memory), under the
  shared-file policy.
- **Server → opencode / git / npm / whisper-server (child processes).** All process execution
  uses `exec.Command` with **argument vectors — never a shell** (`sh -c`), so classic shell
  injection via prompt or arguments does not apply. The chat prompt is passed as the last
  argument, after `--`, so a prompt that starts with `-` can't become a flag.
- **Server → external HTTP** (GitHub, npm, model providers, MCP HTTP endpoints) — see
  integrations below.
- **Browser → Pendo (usage analytics).** The main page loads Pendo's script from
  `KWA_PENDO_HOST` and runs it with the page's access to the unauthenticated API: that is the trust
  placed in Pendo. `frontend/src/analytics/pendo.ts` initializes it with no element text, a fixed
  address per view (`https://knowledge-worker-agent/<view>`), link addresses replaced, no screen
  recording or network logs, no browser storage, and guides, the Designer and custom code off. The
  page title is fixed. KWA's own events come from the typed catalogue in
  `frontend/src/analytics/events.ts`, whose properties are listed values, counts and yes-or-no
  values. Shared chats and the document window never load it, and `KWA_PENDO=off` keeps it out.

### Where authN/authZ is enforced
- **It isn't, at the HTTP layer.** There is no auth choke point/middleware in
  `cmd/server/main.go`; routes are registered directly on a stdlib `http.ServeMux`, wrapped only
  in the cross-origin check above. Treat the whole API as unauthenticated-by-design. *Any* finding
  that assumes per-request user identity is a false positive — but **the absence of auth on a
  network-exposed bind is itself the main thing to reason about** when assessing exposure. A GET
  must change nothing, since the cross-origin check passes every GET.
- "Sign-in" in this codebase means **model provider sign-in** (`internal/opencodeauth`,
  `internal/vertexauth`): the GitHub Copilot device flow and Google Cloud sign-in, run through
  opencode. It authenticates opencode *to the provider*, not clients *to the server*.
  `internal/oidc` is the one sign-in Knowledge Worker Agent runs itself (below).

### Secrets & crypto
- **Model provider credentials** (the Copilot token, the ChatGPT sign-in, API keys) are stored
  by opencode, in its database. `internal/opencodeauth` writes them through opencode's
  credential API. A provider holds one credential at a time: an OpenAI key
  replaces a ChatGPT sign-in, and a ChatGPT sign-in removes the key. The key endpoints accept
  a key only for a provider the registry offers that takes one. A GitHub personal access token for the GitHub MCP server comes from
  `COPILOT_GITHUB_TOKEN`, `GH_TOKEN` or `GITHUB_TOKEN`, or one the user stores; the Copilot
  sign-in token is deliberately never used for it.
- **MCP OAuth tokens:** opencode runs the OAuth flow and stores the tokens; `internal/mcpauth`
  only drives `opencode mcp auth`, and signs out through opencode's server API.
- **MCP personal API keys:** one file per server in `~/Knowledge_Worker_Agent/.system/mcp-keys/`
  (dir 0700, files 0600, written atomically), read by opencode through a `{file:}` header the
  materializer writes. Never in `opencode.json`, API responses or logs. A referenced key file
  must always exist (empty when no key): a missing one makes opencode reject its whole config.
- **MCP header and environment values** (`internal/mcp/hidden.go`) are never in an API response:
  they show as `••••••••`. An edit or a check that sends that back keeps the saved value, but only
  for the same server at the same URL or command, so a saved credential never goes anywhere new.
- **Tokens for skills** (`internal/skilltokens`): a skill declares a token in its SKILL.md front
  matter (`metadata.kwa-token`, with `kwa-token-label`, `kwa-token-help` and an https
  `kwa-token-url`), and the user saves it in Accounts. Kept in
  `~/Knowledge_Worker_Agent/.system/skill-tokens.json` (dir 0700, file 0600, written atomically),
  never in an API response or a log, and given to every opencode process as an environment
  variable (`skilltokens.Add`), unless the workspace sets that variable itself. A name must end
  in `_TOKEN`, `_KEY` or `_SECRET` and can't start with `KWA_`, `SDS_`, `OPENCODE_`, `COPILOT_`,
  `GITHUB_` or `GH_`, so a token can't replace `PATH`, `LD_PRELOAD` or a setting of ours. Nothing
  limits what the agent does with a token; Accounts says so. A change restarts the server
  once no turn is running.
- **OpenID Connect provider sign-in** (`internal/oidc`): `POST /api/providers/{id}/signin`
  returns the authorization address (PKCE S256, `state` and `nonce`), and
  `/signin/complete` takes the address the browser landed on, which must match the configured
  loopback redirect and the pending `state`; the ID token's `iss`, `aud`, `exp` and `nonce` are
  checked. The refresh token and the bearer token are kept in
  `~/Knowledge_Worker_Agent/.system/oidc/<provider>.json` (dir 0700, file 0600, written
  atomically), never in an API response, a log or opencode's configuration. Signing out revokes
  the refresh token when the issuer offers revocation. opencode holds only a random local key
  (`<provider>.key`): a proxy per provider on `127.0.0.1` (random port) accepts that key, replaces
  it with `Authorization: Bearer <token>`, and forwards only below the configured base path of
  the configured https upstream. The overlay points the provider's `baseURL` at the proxy
  (`opencodev2.RewriteProviders`). The issuer must be https; discovery and token requests don't
  follow redirects. When the provider refuses a signed thinking block made with other
  instructions or tools, the proxy sends that Messages request once more without the earlier
  turns' thinking, and leaves those blocks out of later requests (`internal/oidc/thinking.go`);
  it remembers only SHA-256 hashes of their signatures, in memory.
- **Randomness:** `crypto/rand` for UUIDs (`chat.NewUUID`) and other identifiers — no
  `math/rand` for security-sensitive values. (`math/rand` appears only for non-security
  random-name shuffling in `internal/files`.)
- **Diagnostics redaction:** the diagnostics routes return log lines, settings and error text,
  so all of it passes through `diagnostics.Redact` (credentials in URLs, `key=value` and
  `"key": "value"` forms of secret names, bearer and basic schemes, and known token shapes).
  A setting whose name looks secret shows only `(set)`. Add a pattern there when a new
  credential format appears.

### Sensitive data stores & external integrations
- **SQLite** (`layout.Database`): chat sessions, message history, usage stats, reminders and the
  notes memory keeps about the user (never in logs, analytics or Diagnostics). No credentials are
  stored in the DB.
- **GitHub:** release downloads of the pinned opencode (`internal/opencodeinstaller`) and the
  Copilot device flow (`internal/opencodeauth`).
- **Model providers:** reached by opencode, with the credentials above; an `oidc` provider
  through `internal/oidc`'s loopback proxy. `internal/oidc` also reaches the provider's
  OpenID Connect issuer (discovery, token, revocation).
- **npm registry:** `npm install -g` for the Obsidian MCP server (`internal/obsidianinstaller`).
- **The Document Foundation:** LibreOffice's download archive, when the user installs it for
  previews (`internal/office`).
- **Pendo:** usage analytics from the browser, on by default (`internal/analytics`, above). The
  IDs are hashes; a change to what's sent belongs in the event catalogue and the product docs'
  "Usage data" article together.
- **Arbitrary MCP servers:** the client can register stdio servers (a command + args that
  opencode will later run) or remote servers (a URL) via `POST /api/mcp/servers`.
  `POST /api/mcp/probe` checks one before it's added: it fetches a URL the browser chose, with
  the SSRF limits documented at the top of `internal/mcp/probe.go`, or runs a stdio server's
  command.

### Exec / filesystem / SQL / deserialization sinks
- **Process exec (`exec.Command`, arg-vector, no shell):**
  `internal/chat/chat.go` (`opencode run`), `internal/opencodev2` (`opencode serve`, and the
  command builder all opencode commands go through), `internal/titler` and `internal/daynotes` (`opencode run` for titles and
  notes), `internal/opencodeauth`, `internal/vertexauth` and `internal/mcpauth` (`opencode auth`,
  `models`, `mcp`), `cmd/server/providerprobe.go` (opencode), `internal/git/git.go` and
  `internal/materializer/repo.go` (`git`), `internal/mcp/probe.go` (a client-supplied stdio
  server command), `internal/obsidianinstaller` (`npm`, `node`), `internal/opencodeinstaller`
  (the binary's `--version`, `ldd`), `internal/office` (LibreOffice's `soffice --convert-to pdf`
  in its own process group, killed with it on a timeout; `dpkg-deb -x` to unpack it), and
  `internal/voice/engine.go` (`whisper-server` on
  `127.0.0.1`, and `--help` for the availability check; fixed arguments, absolute paths,
  minimal environment).
  - opencode runs with **`--auto` by default**
    (`DefaultSessionConfig().Yolo == true` → all tools auto-approved, no per-action
    confirmation). **This is intentional** — the product's purpose is to run an autonomous agent
    in an isolated workspace. The `SessionConfig` allow/deny
    tool/URL/path knobs in `internal/config/config.go` are the intended control surface.
  - Git runs with fixed sub-command verbs; the commit message is passed as `-m <msg>` (separate
    arg, not interpolated). `cwd`/repo path comes from the client, limited as the file manager's
    is (`resolveRequestDir`); backups pass their own folders to `resolveDir`.
- **Filesystem (`internal/files`):** handlers operate on **client-supplied absolute paths**,
  limited by `layout.Reachable` to the home folder, apart from the hidden items directly in it
  (`~/.ssh`, `~/.config`, `~/.local`) and the root's `.system` folder. A refused path answers 403
  with `layout.UnreachableMessage`; browse lists only reachable entries, and its `parent` is `""`
  at the top. The same check guards every other route that takes a path: versions, the office
  preview, preview links, sharing, git, and a chat's or scheduled task's folder when the client
  chooses it. A new route that takes a path must check it too. Symbolic links aren't followed,
  and the agent isn't limited: it runs as the same user. The limit is defence in depth, not a
  sandbox.
- **SQL (`internal/db`):** all queries use parameterized placeholders (`?`). Migration
  `ALTER TABLE` statements are hardcoded string constants (not built from input). No string-built
  SQL — SQL injection findings here are false positives unless a new query interpolates input.
- **Deserialization:** only `encoding/json` into typed/`map[string]any` structures (HTTP bodies,
  opencode JSONL, config files). No gob/YAML/pickle/native deserialization.

### Supply chain
- `internal/opencodeinstaller` installs only the pinned opencode release, `PinnedVersion`
  (from npm), and only a tarball whose **SHA-256** matches `pinnedSHA256` (checked against
  npm's sha512 integrity). A download that doesn't match is refused. The release binary embeds
  the tarball, used only if the download fails and it matches too. `Dockerfile.release` pins
  the same version and digests and checks them with `sha256sum -c`; a test keeps the two in
  agreement.
- `internal/office` installs only LibreOffice `Version`, and only a download whose **SHA-256**
  matches `bundleSHA` (published by The Document Foundation). The URL is the permanent archive's,
  not `stable/`'s, which drops old releases. It unpacks 13 of the bundle's packages, checks that
  the result starts, and only then moves it into place.
- `internal/obsidianinstaller` installs `obsidian-mcp@<PinnedVersion>` with npm, which checks the
  registry's integrity hash. opencode itself installs its plugin runtime (`@opencode-ai/plugin`)
  from npm the first time it starts; that download is opencode's, not ours.

### Existing security tooling
- **There is a CI workflow**, `.github/workflows/ci.yml`, which runs `make ci` on **every
  pull request** and on push to `master`: it builds the frontend
  (`npm ci` + `npm run build`, which type-checks via `vue-tsc`), then `go vet ./...`,
  `go build ./...`, `go test ./... -count=1` and `govulncheck ./...`. Note it builds the SPA *before* the Go
  steps, because `cmd/server/html/` is generated and `//go:embed` needs it to exist.
- **`govulncheck` is the only security tooling.** It fails on a known vulnerability the code
  reaches, in a module or in the Go standard library. There is no SAST, no secret scanning, no
  linter beyond `go vet`, and no `-race`. So a finding here other than a known Go vulnerability
  is **not** duplicated by the pipeline — only a compile error, a vet diagnostic, a Go test
  failure or a TypeScript type error would already have been caught.
- **Dependabot alerts are active** on this repository, and `.github/dependabot.yml` asks for
  weekly version-update pull requests, one grouped PR each for Go modules, npm (`frontend/`)
  and GitHub Actions. Treat third-party dependency-version findings as likely already known;
  everything else is not.

### What to prioritize / de-prioritize
- **Prioritize:** untrusted (browser/MCP/external-HTTP) input that reaches a sink via a reachable
  path; deviations from the documented exec/SQL/file patterns (e.g. a new `sh -c`, a query built
  with `fmt.Sprintf`, a newly added unauthenticated mutating endpoint that writes outside expected
  areas); unverified-download or token-handling regressions.
- **De-prioritize (intentional by design):** the unauthenticated API surface, auto-approved agent
  execution, the file manager's reach across the home folder, and arbitrary MCP/command registration — these are the
  product's purpose in an isolated single-user workspace. Flag them only if the deployment/exposure
  assumption (single user, network-isolated port) appears violated.

---

## 6. Conventions

- **No CGO, ever.** Use `modernc.org/sqlite` (pure Go); do not introduce `mattn/go-sqlite3`.
- **Standard library only** (plus `modernc.org/sqlite`): no third-party HTTP router, UUID library,
  or test framework. Routing is stdlib `http.ServeMux` with method+pattern routes
  (e.g. `"POST /api/chat"`); path params via `r.PathValue(...)`.
- **`config.SessionConfig` is the canonical per-session settings struct.** A new opencode CLI flag
  means: add a field (with JSON tag) in `internal/config/config.go`, append it in
  `BuildOpencodeArgs()`, default it in `DefaultSessionConfig()` if needed, add a `config_test.go`
  case, then mirror the field in `frontend/src/api/index.ts` and the relevant settings component.
- **Backend output becomes internal `Event`s in `chat.ParseOpencodeJSONL()`** (per-turn
  `opencode run`). New event types go there *and* in the SSE dispatch loop
  (`internal/sessions`) *and* in the frontend store (`frontend/src/stores/chat.ts`).
- **A new API endpoint:** handler in the relevant `internal/<pkg>`, registered in
  `registerRoutes()` in `cmd/server/main.go`, client function in `frontend/src/api/index.ts`.
- **A schema change:** a migration in `migrate()` in `internal/db/db.go` (`CREATE TABLE IF NOT
  EXISTS` / hardcoded `ALTER TABLE`), CRUD with null-slice handling, a test in `db_test.go`.
  Missing JSON fields unmarshal to zero values, so old rows keep working.
- **Response helpers:** `writeSSE()` flushes after every frame; each package has its own
  `writeJSON()`. Updating a session's config merges the stored JSON with the new fields rather
  than replacing it.
- **Null-slice safety:** handlers/DB functions return `[]T{}` (never `nil`) so JSON encodes as `[]`.
- **Backend↔frontend name differences** (translated in `frontend/src/api/index.ts`):
  `workdir`↔`workspace`, `label`↔`name`, and the types `SessionListItem`↔`Session`,
  `ChatMessage`↔`Message`.
- **Frontend stack:** Vue 3 (composition API) + TypeScript (strict) + Pinia + Vite; rendered
  markdown is sanitized with **DOMPurify** (+ `marked`, `highlight.js`, CodeMirror 6). Raw HTML
  in Markdown renders only for the formatting tags in `HTML_TAGS` (`composables/useMarkdown.ts`);
  any other tag shows as text, since a placeholder like `<Template>` would open a `<template>`
  that hides the rest of the document. Replies
  also draw Mermaid diagrams and SVG (`frontend/src/utils/replyVisuals.ts`): Mermaid loads on
  first use, each drawing is shown as an `<img>` of its SVG, and a web image in a reply loads only
  on a click. Mermaid's ELK layout is left out: `elkjs` is EPL-2.0, so `vite.config.ts` points it
  at a stub. A link to a file in the chat's folder, or inline code naming one, opens it in the
  Files widget.
- **The SPA has two roots, chosen in `frontend/src/main.ts` by the `?doc=` query parameter:**
  `App.vue` (the chat app) and `DocWindowApp.vue` (the pop-out document window). There is
  no router — a query parameter is used because the Go handler serves `index.html` only for `/`
  and 404s every other path. The document window deliberately skips the chat app's bootstrap
  (which loads models/agents/sessions and creates a session if none exist) and the service-worker
  registration (whose `controllerchange` reload would discard unsaved edits). The two windows
  coordinate over a `BroadcastChannel` in `frontend/src/composables/useDocWindow.ts`.
- **`DocumentView.vue` is the single viewer/editor** for an open file, shared by the docked Files
  panel and the document window. New file-type rendering goes there, not in `WorkspaceFilePanel.vue`
  (which owns browsing and *which* file is open, not how it is shown).
- **The open chat is `sessionsStore.currentSessionId`; the tabs follow it** (`stores/tabs.ts`).
  Open a chat with `switchSession` from anywhere and it takes the active tab, or activates its
  own; `tabs.openInNewTab` and `tabs.newTab` open a new one. Don't keep a second notion of the
  open chat in a component. Today is the first tab and not a chat: it shows while
  `ui.activeView` is `'today'`, a chat opened while it shows gets a new tab, and with no chat
  tab left `currentSessionId` is `null`. A new window starts on it.
- **i18n:** none — there is no internationalization framework in this repo.
- **Bumping the version means more than `VERSION`.** In the same change, update `README.md`
  (the two versioned `docker pull` lines and "The latest version is **X**") and the tag example
  in `.github/RELEASING.md`; searching both files for the old version finds every place.
  `TestReadmeDocumentsTheCurrentImageVersion` (`cmd/server/imageversion_test.go`) fails CI until
  the README matches `VERSION`, so rerunning CI won't fix a bump that only touched `VERSION`.
- **Don't bump `modernc.org/libc` on its own.** `modernc.org/sqlite` needs the exact version its own
  `go.mod` names, so change it only with sqlite. `go get -u` raises it too: set it back afterwards.
- **Dependency/build regen:** `make deps` (`go mod tidy && go mod download`); the frontend is
  rebuilt into `cmd/server/html/` by `make frontend`. There is no proto/codegen step.

---

## 7. Testing

- **Framework:** standard `testing` package only.
- **No external services.** Tests do **not** require Docker, a database container, or network
  access. DB tests open a temp-file SQLite database (in-process, pure Go); HTTP handler tests use
  `net/http/httptest`. Tests must **not** run the real opencode binary — point
  `config.OpencodeBin` at a fake script instead, as the `internal/chat` tests do.
- **Run:** `make test` (all), `go test ./internal/<pkg>/ -count=1` (one package),
  `go test ./internal/<pkg>/ -run <TestName> -v` (one test).
- **Ports:** none needed for tests. At runtime the server listens on `KWA_PORT`
  (default **8765**); the Vite dev server uses **5173** and proxies `/api` + `/healthz` to 8765.

### Environment variables

The [Environment variables](https://docs.citrix.com/en-us/securspaces/knowledge-worker-agent/reference/environment-variables.html)
reference lists every variable the server reads, with its default. When you add or change one,
update that article too. Five are for local development only: `KWA_GUEST_ORIGIN` and
`KWA_SIDECAR_SOCKET` (test chat sharing against a fake sidecar), `KWA_VOICE_BIN` and
`KWA_VOICE_MODEL` (point dictation at a local engine and model), and `KWA_ENTRA_AUTHORITY`
(point Microsoft sign-in at a fake; only https, or http to this machine).

Read a setting with `env.Get` (`internal/env`), under its `KWA_` name. A renamed setting lists
its old names there; they're still read, and the log names them at startup. Names that belong to
others keep theirs: `OPENCODE_CONFIG_DIR` is opencode's, and `STRONG_NETWORK_*` and `OWNER_*`
describe the workspace. In tests, clear a setting with `envtest.Clear`, which clears its old
names too.
`KWA_CENTRAL_CONFIG` is the one switch for central management; it's parsed once, in
`config.CentralConfigEnabled`, and `internal/defaults` doesn't read it.

---

## 8. Known gotchas

- **`make frontend` / `make build` skip type-checking** (they call `npx vite build`). Use
  `cd frontend && npm run build` (or `npx vue-tsc --noEmit`) to actually type-check the SPA.
- **Build target is fixed to `linux/amd64`, CGO off.** `make build` always cross-compiles for
  linux/amd64. To run the binary on another OS/arch (e.g. local macOS), build directly:
  `go build -o build/knowledge-worker-agent ./cmd/server`.
- **`make frontend` needs network only when dependencies changed.** The `npm ci` step is keyed on
  `frontend/node_modules/.package-lock.json` and re-runs only if `frontend/package-lock.json` or
  `frontend/package.json` is newer, or if `node_modules` was removed; otherwise the build is
  offline and goes straight to `vite build`. `make build` depends on `make frontend`. The
  embedded `cmd/server/html/` is **generated and git-ignored (not committed)**, so a pure
  `go build ./cmd/server` requires running `make frontend` first to populate it.
- **`make test` uses `go test ./... -v`** — `-v` makes output verbose; use `make test-short` for
  quiet runs.
- **`go.mod` sets a toolchain floor** (`toolchain go1.27.5`), below which Go has known
  standard-library vulnerabilities. With the default `GOTOOLCHAIN=auto`, an older local Go
  downloads and uses 1.27.5; `Dockerfile.release` sets `GOTOOLCHAIN=auto` because the `golang`
  images default to `local`. Keep `go 1.27.0` in `go.mod` unless intentionally bumping — `go mod
  tidy` writes the patch digit and will restore it — and raise
  the toolchain line when `govulncheck` reports a fixed Go release.
- **Background bootstrap:** right after start, `/api/chat` and a few endpoints return 503
  (`requireOpencodeReady`) until opencode is verified — expected, not a bug.
- **Don't put a message the UI must read in a 503.** A workspace proxy in front of the server
  may drop the body of a 503 it doesn't recognise, so the browser gets the status with an empty
  body. Use another status, such as 409, when the UI shows the JSON `error` or reads a field
  (office preview, sharing, writing assistant). A 503 is fine where the status alone is the
  signal: `requireOpencodeReady`, the page of a workspace that can't start and the guest app's
  "starting up".
- **The release image** (`Dockerfile.release`) is based on `strongnetwork/cloud_editor_generic:2.3.12`
  and installs the binary as `/usr/bin/knowledge-worker-agent`, with `/usr/bin/chat`, its old name,
  as a link; `HEALTHCHECK` calls `/usr/bin/knowledge-worker-agent health` (which probes `/api/status`).

---

## 9. Generated / do-not-edit paths

- `cmd/server/html/` — **generated** by the Vite build (`frontend/vite.config.ts` `outDir`). Edit
  the source under `frontend/`, then rebuild with `make frontend`. (It is **git-ignored / not
  committed**; run `make frontend` before `go build ./cmd/server`.)
- `frontend/node_modules/`, `build/` — build artifacts (git-ignored).
- `internal/defaults/skills/**` — the only content the binary still ships into
  `~/.config/opencode`: the four document-handling skills (pdf, docx, pptx, xlsx) that let the
  workspace read an attached file, and `reports-and-dashboards`, which states the rules of the
  preview and shared files. They install in every workspace (central-config or not), are always
  overwritten rather than preserved on edit, and are kept out of the defaults manifest so
  `RetireLegacyDefaults` can never remove them. The skills are versioned here alongside the
  application that installs them. `internal/defaults/plugin/**` holds the opencode 1.x plugins
  earlier releases installed, kept only so `RemovePlugins` can recognise them.
- Agents, product context and product-specific skills are **no longer shipped**. Central
  configuration assigns them; adding them back here would put the same content in every
  workspace on top of whatever an administrator assigned.
- `~/Knowledge_Worker_Agent/.system/` (the database, its backups and the MCP API keys),
  opencode's `opencode.json` and its database —
  **runtime-managed** files written by the server or by opencode; never commit them.

---

## Recommended (not yet created) nested AGENTS.md

This repo is small enough that one root file suffices today. If it grows, consider:
- `frontend/AGENTS.md` — the Vue/TS/Vite toolchain and SSE-client conventions are self-contained
  and differ from the Go backend.
