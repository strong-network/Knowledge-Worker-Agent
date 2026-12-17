# Changelog

Each release published to this repository adds an entry here, newest first. Version numbers
come from the `VERSION` file. Entries before the first public release are reconstructed from
the project's history, starting after 1.1.2.

## Unreleased

- First public release.

### Added

- **A notice when your workspace has an update.** When a new version of the workspace's image is
  ready, a banner at the top of Knowledge Worker Agent says so, with **Open SecurSpaces console**,
  which opens the project's page in the console, where the workspace's card offers **Update**. So
  people who use Knowledge Worker Agent as an installed app learn about updates without visiting
  the console. Knowledge Worker Agent reads the notification the platform already sends, while
  the app is open, and never marks it read. The banner goes away once the workspace runs a newer
  version, or when you dismiss it. Set `KWA_UPDATE_NOTICE=off` to turn it off.

### Added

- **Video and audio play in the Files panel.** Opening an MP4, WebM, MOV or other video file in
  the Files panel or the document window plays it there, and so do MP3, WAV, M4A and other audio
  files, streamed from the workspace so you can seek without waiting for the whole file. When the
  agent replaces the file, the player loads the new one where you were. When the browser can't
  play a file's format, or the agent is still writing it, the player says so and offers the
  download. A shared chat's guests get the same players.
- **Video and audio play in replies.** A video or audio file from the chat's folder that the agent
  shows in its reply, as it shows an image, plays in the chat, with Download beside it. The agent
  is told it can do this.

### Fixed

- **Files over 2 MB no longer fail to open.** Images of any size show in the Files panel, read
  straight from the workspace. Other files over 2 MB, which the panel can't show, offer the
  download instead of failing with "Failed to open file".

## 2.4.1 (2026-12-11)

### Fixed

- **Thinking works again in chats from before 2.4.0.** A chat that used Thinking before the
  update to opencode 2.5.1 failed on Thinking afterwards, with "Invalid `signature` in
  `thinking` block. The block is bound to a different conversation", because its earlier
  thinking was made with other instructions and tools. When a provider you sign in to with
  your organization's account refuses such thinking, Knowledge Worker Agent now sends the
  request again without the earlier turns' thinking, which the chat doesn't need to go on, and
  leaves it out of the chat's later requests.

## 2.4.0 (2026-12-11)

### Security

- The Go toolchain floor is 1.27.5, which fixes six standard-library vulnerabilities in 1.27.4
  that the server reaches: excessive memory or CPU use from crafted media types, multipart field
  names, JSON input, host names and proxied trailers (GO-2026-7037, GO-2026-7039,
  GO-2026-7038, GO-2026-7051, GO-2026-7052), and an `https://` proxy that could read an HTTPS
  request to a host the client had reached through it over plain HTTP (GO-2026-7049).
  `golang.org/x/net` is v0.64.0, which fixes GO-2026-7051 and GO-2026-7052 in its own copy of
  that code.
- DOMPurify, which sanitizes rendered Markdown and drawings, is 3.5.1, fixing two advisories
  (GHSA-hrxw-jjj6-2g2j, GHSA-qm7q-q8h9-jg8q) in an option the app doesn't use.

### Changed

- **opencode 2.5.1.** At its next start, Knowledge Worker Agent replaces opencode 2.2.5 with 2.5.1,
  and the release image embeds 2.5.1 as its fallback copy. GitHub Copilot's model list is now
  the one your Copilot account offers, and its **Auto** model, which picks a model for each
  session, isn't offered. Pinning 2.2.5 again keeps every chat, including turns taken on 2.5.1.
- **opencode's automations stay off.** From opencode 2.4, the agent can schedule prompts and
  commands that opencode runs inside its server, outside any chat, so their results would never
  show. The configuration Knowledge Worker Agent hands opencode turns them off; scheduled tasks
  and reminders do that work. A central configuration that sets `automations` keeps its
  setting.
- **`CLAUDE.md` files aren't followed.** From opencode 2.3, a folder's `CLAUDE.md`, and
  `~/.claude/CLAUDE.md` when there's no global `AGENTS.md`, become instructions for the agent.
  Knowledge Worker Agent sets `OPENCODE_DISABLE_CLAUDE_CODE_PROMPT=1` for opencode, unless the
  environment sets it or `OPENCODE_DISABLE_CLAUDE_CODE`. Skills in `.claude` folders still load.
- **A response waits for the work the assistant left running.** When the assistant runs a
  command or a sub-task in the background, the response now waits for it and then answers its
  result, in a new paragraph. Before, that answer came in a reply the chat never showed. While it
  waits, the chat says **Waiting for a command to finish...** (or a sub-task, or several
  background jobs), with the jobs in its hover text; shared chats show no job details. **Stop**
  ends the jobs too: `opencode run` now gets a SIGTERM, which cancels them, before it's killed.
  A response waits an hour in all, and a scheduled run 20 minutes; then the jobs are cancelled
  and the assistant finishes its reply.
- **Looking up connector tools isn't listed.** Before most connector calls, the assistant looks
  the tool up in opencode's catalog; that lookup no longer adds a **Finding connector tools** row.
  One that fails still shows.

## 2.3.0 (2026-12-01)

### Added

- **Sign in to a model provider with your organization's account.** A provider in the central
  configuration can take `kwa.auth.type` `oidc`: each user signs in to the organization's
  OpenID Connect identity provider in **Accounts & connections**, by opening the sign-in page and
  pasting back the address their browser lands on. Knowledge Worker Agent renews the sign-in
  before it expires, adds it to opencode's requests through a local proxy, and keeps the token
  out of opencode's configuration; **Sign out** revokes it. Diagnostics shows the account and
  when the sign-in expires and was last renewed, never a token. A provider can use opencode
  2.x's `providers` schema; an artifact that declares the same provider in both schemas is
  ignored, with a warning. A provider whose sign-in type this version doesn't know shows as
  needing a newer version. **Test** explains a model the provider doesn't serve (HTTP 412), a
  usage limit (429) and a gateway policy refusal (446). The example configuration adds
  `gateway.json`.
- **Today.** A page that opens first, in a tab of its own before the chats: the leftmost tab,
  which can't be closed, with the number of things that need you now. **Needs you** lists the
  chats waiting for your answer, with the agent's question, and scheduled tasks waiting for a
  decision about a missed run, with **Run now** and **Skip**; then chats with a result you
  haven't seen. **Scheduled today** lists today's runs, done, failed, running or still to come.
  **Start a new chat…** sends a message in a new tab. A new window opens on Today, and a reload
  keeps the tab that showed; closing the last chat shows Today instead of a new chat. On
  screens 768 pixels wide or less, Today is first in the sidebar. The day is the browser's: the
  page turns at its midnight and when its time zone changes.
  `GET /api/sessions/activity` says what a waiting chat waits for and whether the assistant has
  replied in a chat, and `GET /api/scheduled-tasks/runs?from=&to=` lists every task's runs in a
  window.
- **Reminders.** Ask the agent to remind you ("remind me on Friday at 9:00 to send the report"),
  and it adds a reminder: by default 9:00 the day before something due on a date, or an hour
  before something due at a time, in your browser's time zone. It can repeat daily, on weekdays
  or weekly. The chat shows **Reminder set**, with **Undo**. On Today, due and overdue
  reminders are under **Do now**, and the next 7 days under **Coming up**, with **Done**,
  **Snooze** (later today, tomorrow, next week or a time you pick) and **Edit**, **Open chat**
  and **Delete**; each with **Undo**. A reminder notifies once when it comes due, in one
  window. Until your first reminder, Today shows examples that fill in a new chat. A chat's
  first message, and the first after a long chat is compacted, tells the agent your local date,
  time and time zone and what's due today. The recall server adds `reminder_add`,
  `reminder_list` and `reminder_update`; scheduled runs can list reminders but not change them,
  and shared chats can't use them. Routes: `/api/reminders`, `/api/time-zone`.
- **Memory.** Ask the agent to remember something ("remember that I prefer short answers"),
  and it keeps a one-sentence note: a preference, a fact, a decision or an activity. The chat
  shows **Remembered**, with **Undo**. A note is about you, such as your role or how you want
  the agent to work in general, or by topic, such as how you want one kind of work done or a
  decision. Notes come into chats a little at a time: notes about you when a chat starts (again
  when they change, every 15 messages, and after a long chat is compacted), and up to 3 notes
  by topic when a message mentions what they're about: one of its words or short phrases ("use
  case" doesn't come up for "use"), or two of them when they're words you use in more than 1
  in 10 of your messages. Activities expire after 30 days, and a note that will date, such as a
  headcount or a rule for one migration, after 90. A note can be **Internal**: the agent keeps
  it out of anything for people outside the company, and chats you share don't get it.
  The agent can search them and forget one when asked. **Settings** > **Memory** lists every
  note under **About you** and **By topic**, with the words that bring a note by topic into a
  chat and when a note expires, to search, add, edit and forget, with **Let KWA remember things**, **Export my memory**
  and **Forget everything**; Today shows **Remembered lately**, or what memory does before the
  first note. Notes that look like a password or key aren't kept. In a shared chat, only
  preferences come in, and the share dialog says how many notes and reminders the chat already
  had. `KWA_MEMORY=off` turns memory off for the workspace; off, KWA neither adds nor uses
  notes, and the agent doesn't see the memory tools. The recall server, **Memory and past
  chats** in Connectors, adds `memory_remember`, `memory_search` and `memory_forget`. Routes:
  `/api/memory`.
- **Reminders in Outlook.** While the Outlook Calendar connector is on and signed in, a
  reminder can also go to your Outlook calendar, so it reaches you while your workspace is
  stopped. The first time, the chat's **Reminder set** row asks: **Always**, **Just this one**,
  **Not this one** or **Never**; after that, **Add to Outlook** or **Not this one**. Today's
  **Add reminders to Outlook** sets **Always**, **Ask each time** or **Never**. KWA itself, not
  the agent, adds a short private event at the reminder time, with no Teams link and shown as
  free, moves it when the reminder is snoozed or edited, and deletes it when the reminder is
  done or deleted before then. It touches only the events it made, and leaves alone one you
  deleted in Outlook. The agent's Access setting for the calendar doesn't change; a
  connector capped at read-only isn't used. Routes: `/api/reminders/outlook`,
  `/api/reminders/{id}/outlook`.
- **KWA learns as you work.** Ten minutes after a chat goes quiet, KWA reads what you wrote
  there with a small model and keeps only what will still matter in a month: at most 2 changes
  at a time, 3 from a chat and 10 in all a day. It reads your messages only, never the agent's
  replies, tool results, files, attachments, guests' messages, temporary chats, scheduled
  runs, chats from before this release or what was said while memory was off. It's told your
  skills, so it doesn't copy what a skill already does. A new note about you, and a change to
  a note you wrote or asked for, is only proposed: **Accept** or **Dismiss** it on Today or on
  the Memory page. Everything else KWA changed on its own is
  listed for 30 days under **Changes KWA made on its own**, with **Undo**. Deleting a chat asks
  whether to forget what KWA learned there; tidy-up keeps it, and says so. Routes:
  `/api/memory/history`, `/api/memory/entries/{id}/accept` and `/dismiss`, and
  `DELETE /api/sessions/{id}?memory=forget`.

- **Learn from your past chats.** Memory doesn't read the chats you had before it, unless you
  ask: **Learn from my chats**, on the Memory page and on Today while you have no notes, reads
  what you wrote in your chats of the last 30 days, not the assistant's replies, guests'
  messages, temporary chats or scheduled runs. It reads the chats used longest ago first and a
  long chat in parts, and keeps up to 30 preferences, facts and decisions, at most 3 from one
  chat, each dated by its chat. Then it reads the names of your chats of the last 30 days and
  proposes up to 3 things you do regularly, such as a report you write. Notes about you wait
  for you to accept them. One **Undo** under **Changes KWA made on its own** takes it all
  back, apart from the notes you accepted. Routes:
  `GET`/`POST /api/memory/learn`.
- **Your Microsoft profile in memory.** While the Microsoft 365 People connector is on and
  signed in, KWA reads your job title, department and manager with its own Microsoft sign-in,
  once a day, and gives them to the agent with your preferences and facts (not in shared
  chats, not while memory is off). The Memory page shows them under **About you**, with a
  switch to leave them out; Diagnostics says whether they're in use. Route:
  `PUT /api/memory/microsoft`.
- **Memory and reminders in Diagnostics and usage data.** Diagnostics shows, in counts, whether
  memory is on, the notes by where they came from, proposals waiting, recent automatic changes,
  chats the background reading couldn't read and why (such as no small model), open
  reminders, and whether reminders can go to Outlook. Usage data adds `reminder_changed`,
  `reminder_outlook_chosen`, `memory_note_changed` (with the note's origin and age in days)
  and `memory_switched`; no reminder or note text is sent.

### Changed

- **The model selector names the models behind Default and Thinking.** Under each one's
  description, the composer's selector shows the model it runs, such as
  `github-copilot/claude-sonnet-5`, without a version tag such as `@default`, or
  **Not available yet** before you sign in to a provider. `GET /api/providers` adds
  `defaultModel`, the model a chat with no model of its own runs.
- **A result that arrives while the browser is closed shows as new.** A chat made since the
  browser last looked, such as a scheduled run's, gets the new-result dot once the assistant
  has replied, rather than counting as seen. Chats made elsewhere join the chat list without a
  reload.

### Fixed

- **Default and Thinking follow a sign-in.** After signing in to a provider or saving its key
  in **Accounts & connections**, the composer showed "Not available yet" under Default and
  Thinking, and Thinking couldn't be picked, until the page was reloaded. The model list now
  reloads whenever a provider becomes usable or stops being usable.
- **Default is the model a chat runs, with two providers signed in.** With Google Cloud and
  GitHub Copilot both signed in, picking Default could set a Copilot model, while a chat with
  no model of its own ran a Google Cloud one. Default now always means the server's default.
  And when the central configuration names a Default model on one provider while another is
  the first signed in, a chat with no model of its own runs the named model too.
- **A Microsoft connector that your organization's sign-in policy blocks says so.** When a
  Conditional Access policy, such as one that requires a managed device, blocks a Microsoft
  connector you're signed in to, the call showed only "Issuer mismatch in authorization server
  metadata", and the agent suggested changing the connector's setup. The call now shows
  **Refused**, with why Microsoft refused it and what to do: sign in from a device your
  organization manages, or ask IT. While a connector uses KWA's Microsoft sign-in, the agent
  is told what the error means too, in its instructions rather than in every message.
- **The window buttons match the sidebar on macOS.** In the installed app with its title bar
  hidden, the window buttons on macOS sat on a grey box, the tab strip's color, over the
  sidebar's header. They now take the color of the row under them: the sidebar on the left,
  the tab strip on the right (Windows and Linux).
- **A Markdown preview no longer stops at a placeholder in angle brackets.** Text such as
  `<Template>` or `<name>` was taken for an HTML tag: `<template>` hid everything after it,
  and unknown tags vanished. In previews, chats and the comparison of changes, HTML in
  Markdown now renders only for common formatting tags (such as `<br>`, `<kbd>`, `<sup>` and
  `<details>`); any other tag shows as written.
- **The agent doesn't search your other chats in a shared chat.** While a chat is shared, the
  agent can't search your other chats or your notes, in your messages or anyone else's, and a
  guest's messages can't use the recall server at all, so the agent doesn't bring other chats
  into one that others read. KWA sets this as the chat's own opencode permissions
  before each turn, which hold whatever agent the chat uses, and which its subagents inherit.
  When they can't be set, the message isn't sent. Coworkers still prompt your agent, with your
  files, connectors and credentials.

## 2.2.2 (2026-11-20)

### Added

- **Folders in the chat list.** Starred and Recent are folders now, and people add their own,
  each with a name and one of six colors, from **New folder** at the top of **Chat sessions** or
  from a chat's **Move to folder**. A chat is in one folder. A folder's menu (**⋯** or a
  right-click) renames it, changes its color or deletes it; deleting moves its chats to Recent.
  The list sorts by last activity or by name; Starred stays first and Recent last, by activity,
  showing its newest five until **Show all**. Folders are kept with the workspace; the sort, and
  which folders are open, are kept per browser.
- **Tabs.** The open chats show as tabs above the chat. Opening a chat takes the active tab, or
  goes to its tab; **Ctrl** or **Cmd** and a click, a middle click, **Open in new tab** and **+**
  open a new tab. Each browser window keeps its tabs across a reload, and a new window starts
  with the last set. In the installed app with its title bar hidden, the tabs are the title bar.
  Not on screens 768 pixels wide or less.
- **Chat status on tabs and in the chat list**: an orange dot when a chat needs input, a turning
  ring while it works, a blue dot for a result not seen yet. `GET /api/sessions/activity` says
  which chats run or wait, and which have new activity.
- **Microsoft 365 as one connector.** Connectors that sign in with the same Microsoft app (client
  ID and tenant) are one entry in **Connectors**, **Microsoft 365**: one switch turns them all on
  or off, with one reload of opencode (`PUT /api/mcp/enabled`), and one sign-in covers every one
  that's on. **Choose services** turns single ones on or off; one turned on later shows
  **Connecting…** while it joins the sign-in, without a sign-in of its own. Signing out signs out
  of all of them, after asking, and turns them off. **Set up your assistant** and **New in your
  workspace** list them once too. `GET /api/mcp/servers` gives each its `group`.
- **What the agent can do with a connector.** A connector Knowledge Worker Agent signs in to has
  an **Access** setting: **Read-only**, **Read and write**, or a choice of tools, listed by what
  they do. **Read and write** asks for confirmation first. The agent can't see or use a tool that
  is turned off, and the chat shows such a call as turned off, with where to change it. A
  connector artifact's `kwa.access` block classifies its tools and sets the default, which is
  **Read-only**; `max: "read"` keeps it there. `GET` and `PUT /api/mcp/servers/{name}/access`
  read and save it.

### Changed

- **The chat list's rows are one line**: the chat's state, its name, and when it was last active
  or a tab icon when it's open in a tab. The list sorts by a chat's last message; renaming or
  starring a chat no longer moves it. Right-click, **Shift+F10** and the context menu key open a
  chat's menu, which has **Move to Starred**, **Move to folder** and **Move to Recent** in place
  of **Star** and **Remove star**; the chat header's **⋯** has them too. Shared chats are in their
  folders with a share icon, rather than a group of their own. The chat header is 44 pixels high.
- Microsoft sign-ins are kept per app, in `.system/entra/apps/`, rather than per connector.
  Existing sign-ins move there at the first start.

### Fixed

- A Microsoft connector whose permission an administrator hadn't granted yet (AADSTS65001)
  stayed signed out until the next sign-in. Knowledge Worker Agent now tries again every 15
  minutes, and the other connectors of the sign-in keep working meanwhile.

## 2.2.1 (2026-11-19)

### Added

- **Usage analytics with Pendo, on by default.** The main page tells Pendo which features are
  used: page views, clicks and a short list of Knowledge Worker Agent's own events, such as a
  message sent or a chat shared. No names, email addresses, messages, titles, file names or
  paths: element text, screen recording, network logs and browser storage are off, and page and
  link addresses are replaced. The visitor is a hash of the workspace ID, the account the
  platform's domain. `KWA_PENDO=off` turns it off completely; `KWA_PENDO_APP_ID` and
  `KWA_PENDO_HOST` point it at another Pendo app or host. Diagnostics shows whether it's on.
  Shared chats and the document window never load it.

### Changed

- **The release image is based on `strongnetwork/cloud_editor_generic` 2.3.12**, up from 2.3.11.

## 2.2.0 (2026-11-16)

### Added

- **OpenAI API keys.** The OpenAI row in **Accounts & connections** takes an API key from the
  OpenAI Platform as well as a ChatGPT sign-in, one at a time: saving a key replaces the
  sign-in, and signing in with ChatGPT removes the key. The row says which one is in use.
- **Anthropic.** Claude models through the user's own Anthropic API key, from the Claude
  Console. Day notes run on the newest Claude Haiku: Anthropic's dated model ids no longer
  rank a release date as a version.
- **GPT presets.** With only OpenAI signed in, **Default** is GPT-6.1 Sol, **Thinking** is
  GPT-6 Astra and day notes run on GPT Luna. Before, Default was whichever model came first
  in the list, Thinking had no model, and with ChatGPT day notes didn't run.
- **Central configuration in a folder of a repository.** `KWA_CONFIG_REPO_SUBDIR` names the
  folder that holds it, so the configuration can live in a larger repository. Only that folder,
  and the files at the repository's root, are checked out.

### Changed

- **A saved API key is tested straight away**, as a sign-in is, so a provider that the
  network refuses says so on its row before a message fails.

### Removed

- **The one-folder migration.** Releases up to 2.1 moved a workspace's files into
  `Knowledge_Worker_Agent` once, and could move them back. This one doesn't: `KWA_MIGRATE` and the
  `migrate` command are gone. A workspace whose files were never moved doesn't start, and every
  page says why; nothing is changed. Start 2.1 in it once to move them.
- **opencode 1.x.** Chats run on opencode 2.x only: `KWA_OPENCODE_MAJOR` is gone, and an
  opencode older than 2.x in `KWA_OPENCODE_BIN` leaves chat unavailable, with the reason in the
  log. What only 1.x used went with it: server mode (`KWA_OPENCODE_USE_SERVER`) and its card
  for approving the agent's next step, the two opencode plugins (a start still removes our
  copies), the one-time copy of 1.x's connector sign-ins, and writing sign-ins and API keys to
  opencode's `auth.json` as well as its database. Diagnostics no longer says how chats run
  opencode. A start logs any retired setting that is still set.
- **The copy of opencode's database from before 2.x.** A start deletes
  `.system/opencode-db-before-2.x.db`, kept when 2.x first opened opencode's database so a
  workspace could go back to 1.x. It often takes more than 1 GB, and nothing can go back now.

### Fixed

- **A provider's help link reaches Accounts.** Central configuration can give a provider a
  `helpUrl`, for the row's **How to get a key** link, but materialization dropped it, so no row
  showed one.
- **Pointing `KWA_CONFIG_REPO_URL` at another repository takes effect.** A workspace that had
  cloned the earlier repository kept updating that clone instead of cloning the new one.

## 2.1.0 (2026-11-12)

### Security

- The Go toolchain floor is 1.27.4, which fixes a standard-library vulnerability in 1.27.3
  (GO-2026-6859: a race in `net/http`'s `MaxBytesReader` could crash an HTTP/1 server).

### Added

- **Sign in with ChatGPT.** On opencode 2.x, **Accounts & connections** offers ChatGPT: the
  user approves in ChatGPT, in this browser or another one (the sign-in link can be copied),
  then pastes back the address the browser lands on. opencode keeps the credential.
- **Tokens for skills.** A skill can ask for a personal token, such as an API token for a
  service its script calls, with `kwa-token` in the metadata of its SKILL.md front matter.
  **Accounts & connections** lists it under **Tokens for skills**, where the user saves it, and
  the agent gets it as an environment variable. Accounts warns that the agent can do whatever
  the token allows: Knowledge Worker Agent adds no safeguards of its own.

### Fixed

- **The installed app with its title bar hidden.** Chrome lets an installed app hide its title
  bar (the arrow next to the window buttons), and the page then runs under the window buttons:
  they covered the sidebar button, the chat's name and the Files panel's buttons, and the
  window couldn't be moved. The top rows now leave room for the buttons, the window moves by
  them, and the buttons take the top row's colour.

## 2.0.4 (2026-11-09)

### Added

- A connector that signs in with Microsoft can name the permission to ask for, with opencode's
  `oauth.scope` in its entry, in place of the one it publishes. Microsoft's Agent 365 servers
  publish theirs as an address, which Microsoft may not find in a tenant; naming the API by its
  application ID avoids that.

### Fixed

- An OpenTelemetry collector that accepted a connection but never answered could hold up usage
  reporting for minutes, and stopping Knowledge Worker Agent or refreshing the configuration
  waited for it. A send now ends within the export interval, at most 30 seconds, and stopping
  cancels a send in progress, whose records go out with the final send. **Diagnostics** shows
  the last successful send apart from a failed attempt, and counts dropped metrics as well as
  dropped events and spans.

## 2.0.3 (2026-11-05)

### Added

- **Usage reporting to OpenTelemetry.** A provider artifact can name an OpenTelemetry collector
  in `kwa.telemetry`, and Knowledge Worker Agent then reports that provider's use to it, with
  the metrics, events and traces Claude Code sends, so the dashboards built for Claude Code
  show Knowledge Worker Agent too. It sends tokens, cost, durations and tool names. Flags add
  prompts, replies, tool inputs and tool output, and resource attributes can name the user or
  the project. **Accounts & connections** tells users what is sent and where, and
  **Diagnostics** shows each collector's last export. Needs opencode 2.x.
- **Microsoft sign-in for connectors.** A connector protected by Microsoft Entra ID, such as
  Microsoft Work IQ, can be signed in to from **Connectors**: Knowledge Worker Agent signs in
  itself, with the app registration that `KWA_ENTRA_CLIENT_ID` and `KWA_ENTRA_TENANT_ID` name,
  and renews the sign-in before it expires. opencode couldn't sign in to these connectors.
  The sign-in sheet words it for Microsoft and shows the account; **Connectors** shows who each
  connector is signed in as, and why a sign-in stopped working. A connector artifact can declare
  `kwa.auth.type: "entra"`, with its own `clientId` and `tenant`.

### Changed

- With opencode 2.x, two of opencode's built-in skills are turned off, so the **Toolbox** doesn't
  show them and the assistant can't load them: `browser`, which drives a browser in opencode's
  desktop app, and `report`, which files an issue with opencode. The assistant can still use a
  browser installed in the workspace, through the shell. A platform configuration that sets its
  own `skill.use` policy for either keeps it.

### Fixed

- With opencode 2.x, every request to a provider with regional endpoints, such as an AI
  gateway, failed with "Invalid URL" when the workspace also offered GitHub Copilot. Checking
  the Copilot sign-in started opencode's server before a region was chosen, so the server never
  had the region's address. The region is now chosen first, and choosing another one in
  **Accounts & connections** restarts the server, which `opencode reload` alone didn't update.
- With opencode 2.x, the **Toolbox** showed no skills, or only opencode's built-in ones, for a
  new chat, and kept showing that for up to 30 minutes. 2.x loads a folder's skills in the
  background and lists only those loaded so far, so Knowledge Worker Agent now waits until the
  list stops changing.

## 2.0.2 (2026-11-04)

### Added

- **Questions from the assistant.** With opencode 2.x, when the assistant asks you something, it
  stops and waits for your answers, where it used to carry on with its own assumptions. Its
  questions are in its response and on a **Question** card, with the answers it suggests and
  room for your own. Your answers go back as your next message, and the assistant continues.
  A scheduled task's run doesn't stop at a question: no one is there to answer, so the
  assistant decides and says what it assumed.
- A Markdown file's preview in **Files** draws its Mermaid diagrams and SVG images, as the
  chat does, in the light or dark theme, with **Copy source** and **Download**. With changes
  highlighted, a changed diagram is drawn in its mark, and a removed one shows as its source.
- **Removed:** the **Approve the assistant's actions** switch in the **Share** window. Guests
  can no longer answer the assistant's requests for approval. The assistant asks for approval
  only with opencode 1.x in server mode, so with 2.x the switch did nothing.

### Changed

- **opencode 2.x by default.** Chats run on opencode 2.2.5 unless `KWA_OPENCODE_MAJOR=1` asks
  for 1.x, which is the way back. A workspace that hasn't moved its files into one folder yet
  runs 1.x until it has, because the move re-points chats through 1.x. The release image embeds
  2.x instead of 1.x, for workspaces that can't reach the npm registry; 1.x comes from GitHub.
  The copy of opencode's database from before 2.x is skipped when it would leave less than 1 GB
  free.

### Fixed

- With opencode 2.x, the assistant reads a file it needs inside Code Mode, such as a long text
  to send to Jira, through the app, instead of starting a web server of its own to serve it.

### Removed

- The **Approve the assistant's actions** switch in the **Share** window. Guests
  can no longer answer the assistant's requests for approval. The assistant asks for approval
  only with opencode 1.x in server mode, so with 2.x the switch did nothing.

## 2.0.1 (2026-11-02)

### Added

- **Setup guide and what's new.** Until the assistant has a model that works, a guide shows its
  two setup steps: connecting a model and connecting apps. Its buttons open **Accounts** and
  **Connectors**, and you come back to the guide when you're done there. When your administrator
  makes a model provider or connector available that you haven't set up, **New in your
  workspace** lists it. Each shows at most once per start of Knowledge Worker Agent. A guide you
  close comes back at the next start until you tick **Don't show this again**; what's new lists
  an item once, unless you choose **Remind me later**.
  Connector and model provider artifacts can say in one sentence what they're for, with
  `kwa.description`.
- **File links in replies.** A file in the chat's folder that a reply links to, or names in code
  such as `report.md`, opens in **Files** with a click. The assistant is asked to link the files
  it mentions.

### Fixed

- A connector your administrator stops assigning is removed at the next start or **Refresh
  configuration**, rather than staying in **Connectors** as a local server that doesn't work.
- In the light theme, a code block in a language the highlighter doesn't know, such as `text`,
  showed dark text on its dark background, in replies and in the Markdown preview. The preview's
  code blocks also lost their inner padding.

### Security

- A web page open in the same browser could act through the app: start the agent,
  add a connector that runs a command, write or delete files. The server now refuses a request
  that changes something when a browser sends it from another origin. It also listens on
  `127.0.0.1` and `::1` only by default, where the workspace platform connects; the images no
  longer set `KWA_HOST=0.0.0.0`, which reached it from the network.
- The app could open any file the server's user could, such as a key in `~/.ssh`.
  **Files**, the folder pickers, previews, earlier versions, sharing and git now open only what's
  in the home folder, apart from the hidden folders and files directly in it, such as `~/.ssh`
  and `~/.config`. A chat or scheduled task can't be given a folder outside it either. A chat
  whose folder is already outside the home folder keeps working, but **Files** can't open it.
- The list of connectors returned their headers and environment variables as they
  were saved, including access tokens such as the GitHub connector's. They now show as
  `••••••••`; editing a connector keeps a hidden value as long as its address or command
  stays the same.
- A file in the workspace opened on its own through the app, such as an SVG image,
  could run script in the app. Every file but a PDF is now served sandboxed, as shared chats
  already did.
- Markdown could run script in the app, from a reply or from a file: as a code
  block's language, shown above the block, or as an earlier version's content in the preview's
  change marks.

## 2.0.0 (2026-10-31)

### Added

- **opencode 2.x, as a trial.** `KWA_OPENCODE_MAJOR=2` installs opencode 2.2.5 beside the
  pinned 1.x and runs chats with it; without the setting nothing changes. Chats, agents, skills,
  connectors, model sign-ins and keys carry over, and connector sign-ins made with 1.x are copied
  across once. Before 2.x first opens opencode's database, Knowledge Worker Agent keeps a copy in
  `.system/opencode-db-before-2.x.db`. To go back, remove the setting: 1.x still has the chats as
  they were before the switch, but not what was said in them with 2.x, and a chat started on 1.x
  after the switch starts without its history on 2.x. Server mode (`KWA_OPENCODE_USE_SERVER`) and
  the one-folder migration need 1.x and don't run with 2.x.
- **Search chats.** **Search chats**, under **New chat** in the sidebar, opens a page that
  searches the titles and messages of all your chats, temporary chats included. It replaces the
  sidebar's search box, which matched titles only. There's one result per chat, best first, with
  the passage that matched, who wrote it and when, and how many more matches the chat has. Words
  match the start of longer words and similar spellings, which come last under **Close
  matches**; put a phrase in quotes to find it exactly. A time range narrows the search to the
  past week, month or year, or to dates you choose. Selecting a result opens the chat at that
  message, with the words highlighted.
- **Diagrams and images in replies.** A reply can draw a Mermaid diagram (a ` ```mermaid ` code
  block) or show an SVG image (a ` ```svg ` block), and each has **Copy source** and
  **Download**, which saves it as SVG. The agent is told the chat shows them, and uses one when it
  explains something better than words. When the workspace has a skill that draws diagrams or
  charts as images, the agent uses it for one worth keeping, such as an architecture diagram, a
  data chart or an infographic, and shows the picture in the reply; quick sketches stay Mermaid.
  Images in a reply show when they're files in the chat's folder, with **Download**; an image from
  the web shows only when you select **Show image**, so opening a chat doesn't tell another site
  you read it. An SVG can't run scripts or load other files. Shared chats show them the same way.
  Diagrams that ask for Mermaid's ELK layout show their source instead: its library isn't
  included.

### Fixed

- Signing in to a connector that comes back to its own address works. A connector can set
  `oauth.redirectUri` in its configuration, and the address you paste after signing in must now
  match the one that sign-in uses, rather than always ending in `/oauth/callback`. Figma needs
  this: it lets OpenCode sign in only with `http://127.0.0.1:19876/callback`.
- A connector whose configuration sets OAuth options, such as Figma, shows as connected after
  you sign in, rather than **Sign-in needed**. **Sign in** on a connector that still has valid
  credentials starts a new sign-in rather than waiting until it times out, and the sign-in's
  technical details show opencode's output as lines of text rather than one character a line.

### Security

- DOMPurify, which sanitizes rendered Markdown, is 3.4.17, fixing three advisories
  (GHSA-cg2g-xh64-v4q7, GHSA-mrv2-3pqr-j5jr, GHSA-c6gr-qvv4-5v3f) in options the app doesn't
  use. `golang.org/x/net` is v0.62.0, fixing two vulnerabilities in its HTML package
  (GO-2026-6866, GO-2026-6860) that the server doesn't reach. Vite, which only builds the
  frontend, is 8.3.5, fixing six advisories in its development server.

## 1.6.0 (2026-10-26)

### Added

- **Temporary chats.** Turn on **Temporary chat** on the New chat page to start a chat that
  isn't saved to your history, or make a chat temporary in its Session settings. A temporary
  chat is deleted, with its folder, 24 hours after the last message from you or the agent, and
  never while the agent is working. Its header and the sidebar's Temporary group show how long
  it has left; select **Keep chat** to save it. Temporary chats and their files can't be
  shared, and a chat that's shared, or whose files are, can't be made temporary. The chats
  that make a shared file self-contained were already temporary, so they're now deleted the
  same way.
- When less than 5% of the workspace's disk is free, a banner at the top says so, with how much
  is left. **Get more space** explains how to increase the disk in the SecurSpaces console
  (Knowledge Worker Agent can't change it itself), links to the console, and offers
  Diagnostics and Tidy up to free up space. The banner goes once there's room again.
- A **Files** button in a chat's header, once the chat has files, shows and hides the Files
  widget. Hidden, it stays hidden in other chats and after a reload, and the chat takes the
  width. A dot on the button says that files are new or updated. On a phone it opens the files
  over the chat, as before.
- **File versions.** A text file in a chat's folder (Markdown, CSV, code) keeps its earlier
  versions: one for each turn in which the agent changes it, one when you save or upload it,
  and one for a change made elsewhere. When a file has more than one, its viewer shows which
  version it is, when and by whom it was made, and how many lines changed since the one before
  ("Since v1: 3 lines added, 2 removed or changed"). Pick another version from the version
  button at the top to read it as it was or download it; **Go to latest** comes back. The 50
  newest versions of a file are kept, for files up to 1 MB, and they go with the file or with
  the chat's folder. **Highlight changes**, on by default, marks what was added or changed since
  the version before.
- **Highlight changes** marks the words that changed in a Markdown preview's paragraphs,
  headings, quotes, list items and table cells, in the lines of a text file or source, and
  whole rows in a table. Added words are tinted and underlined, with a bar beside their
  paragraph or line. A paragraph or line that's new, rewritten, or only formatted differently
  is marked whole. A list item renumbered because one above it was removed isn't marked.
- **Show deletions**, next to **Highlight changes** and off by default, shows what was removed
  since the version before, struck through where it was: words within a line or paragraph,
  and whole paragraphs, list items, table rows and lines. Removed text isn't part of the file:
  it's left out when you copy from the preview or save. Your choice is remembered.
- **Side chats.** **Ask on the side** in a chat's ⋯ menu opens a side chat for a question that
  shouldn't interrupt the chat. The agent there knows everything in the chat so far and works
  in the same folder, so it can read and change the same files, but nothing you ask comes back
  to the chat. A side chat is a temporary chat: the sidebar lists it under its chat, its header
  links back to the chat, and **Keep chat** saves it. A chat's folder stays while a side chat
  of it works there, so deleting the chat leaves the side chat's files.

### Changed

- The agent's avatar has a small pixel display for a face, which shows what the agent is
  doing. Its eyes glance around while it thinks, and they turn to ^ ^ when a reply is ready.
  While the agent works, the display follows its latest step: a scanner while it updates its
  plan, a magnifier while it searches, arrows while it reads a web page or uses a connector,
  lines of text while it writes, and a spinner otherwise. While it waits it blinks and, every
  30 seconds, plays a short animation (snooze, pong, twinkle or a glider), but not while
  you're typing. Avatars in a chat are larger, 32 px (28 px on phones), so the display
  reads. Only the newest reply's face moves, and each state shows a still picture when your
  system asks for reduced motion.
- **One ⋯ menu per chat.** A chat in the sidebar has a ⋯ button in place of its row of icons,
  with Star, Rename, Share, Make temporary and Delete. It shows when you point at the chat or
  reach it with the keyboard, and always on touch screens. The menus work from the keyboard: the
  arrow keys, Home and End move through them, and Escape closes them.
- The ⋯ (**More actions**) at the right of a chat's header opens the chat's actions: Share,
  Star, Rename, Make temporary, **Chat settings**, **Open folder in VS Code** and **Delete chat**.
  It replaces the header's VS Code and Session settings buttons, and puts Share, Star and Delete
  within reach on a phone, where the sidebar is a drawer. A starred chat shows a star after its
  title.
- A file in the Files widget has a ⋯ button in place of its row of icons, with **Open in new
  window** and **Copy contents** (for text files) as well as Download, Share, Rename, Duplicate
  and Delete. In a temporary chat, Share says to keep the chat to share the file.
- The Files widget takes the right side of the page, top to bottom, beside the chat rather than
  floating as a card below its header. Its header, or an open file's, sits in line with the
  chat's header, whose **Files** and ⋯ buttons move left to make room. The list no longer
  collapses in place: the **Files** button shows and hides the widget.
- Diagnostics shows the disk's free space even before the files have moved into one folder.

### Fixed

- A chat no longer gets stuck on "messages: text content blocks must contain non-whitespace
  text". A reply of only blank lines left a blank block in the chat's history, and because every
  message replays the history, the Claude models rejected every later message, whichever model or
  agent was chosen. Such blocks are now left out of each request, so affected chats work again
  with their context. If the error still comes up, the chat starts a fresh conversation and says
  so, as it does for an unreadable attachment.

### Security

- opencode is pinned to v1.19.4, the latest 1.x release. It updates opencode's bundled runtime
  with security fixes.

## 1.5.5 (2026-10-21)

### Added

- **Regional endpoints for a model provider.** A provider artifact in central configuration
  can list the regions a provider is served from, under `kwa.endpoints`, and read the one in
  use from `{env:KWA_ENDPOINT_<PROVIDER ID>}` in its options. The workspace uses the fastest
  region it reaches, unless the user picks one under **Accounts & connections**, which shows
  each region's response time. The choice is kept across restarts.
- **Vertex models are found automatically.** The workspace asks Vertex, or an AI gateway in
  front of it, about each chat model in opencode's catalogue, with a request that is refused
  before any text is generated, and offers the ones it may use. This replaces the hand-kept
  Vertex model list, which still offered a model an organization policy blocked and lacked
  newer ones such as Claude Sonnet 5.5. It runs at startup and with every model refresh. A
  check that gets no answer keeps the model's last result, and a provider artifact's
  `whitelist` or `blacklist` still narrows what is offered.

### Changed

- The agent's avatar in a chat is the product's robot, and it shows what the agent is doing:
  it glances around while it thinks, reads along while it works and squints happily when a
  reply is ready. While it waits it blinks and, every 30 seconds, ducks, peeks or leans in,
  but not while you're typing. Only the newest reply's robot moves, and nothing moves when
  your system asks for reduced motion.
- The agent's plan is at the top of its reply, under its name, instead of in a panel beside
  the chat. It stays open and updates as the agent works, then folds to one line, such as
  **Plan: 4 of 5 done**, when the reply is finished; select it to open the plan again. Only the
  newest reply shows a plan. Phones and the shared-chat page show it the same way.
- The Vertex connection test calls the address and headers central configuration gives
  opencode, so it tests an AI gateway in front of Vertex rather than Vertex itself.
- In server mode (`KWA_OPENCODE_USE_SERVER`), each `opencode serve` starts with the server's
  current environment, so it sees a newly chosen region.
- The Go toolchain floor is 1.27.3, which fixes a standard-library vulnerability in 1.27.2
  (GO-2026-6809: compromised intermediate certificates were trusted).

## 1.5.4 (2026-10-16)

### Added

- **Share a file from a chat.** Share a report, a dashboard, a small tool, a Markdown file, a
  PDF or an image with chosen people in the project, or with everyone in it. Each shared file
  gets a workspace app and a port of its own (`KWA_ARTIFACT_PORTS`, default `8770-8799`).
  People see its current version in a small viewer page, with an **Updated — Reload** notice
  and, if you allow it, **Download**.
- Shared files can't load or send anything: they're served under a content policy that blocks
  every load and connection. Before sharing, a check lists what wouldn't work, such as scripts,
  styles, images or fonts from the internet or from other files.
- Shared Markdown files are rendered on the server, in the GitHub flavour, without the HTML
  written into them.
- **Make self-contained:** a background chat rewrites a copy of a file that loads things from
  outside. The result replaces the file only if it passes the check and the file hasn't
  changed meanwhile; the original is kept in `.system/artifact-backups`.
- The **Artifacts** page lists every shared file with its status (Shared, Needs attention,
  Fixing, Missing, Unavailable, Removed or Turned off) and **Copy link**, **Open**, **Change
  sharing**, **Repair** and **Stop sharing**, with guidance while nothing is shared.
- In the **Files** panel: **Share** on a file's row and a mark on shared files. A shared file
  follows renames and moves, and deleting it asks first.
- HTML files opened in the app run their scripts, on a preview origin of their own
  (`KWA_PREVIEW_PORT`, default `8769`), and offer a new tab when the preview can't load.
- A bundled `reports-and-dashboards` skill builds reports and dashboards as one self-contained
  file, and tells you when you can share it. It asks `GET /api/artifacts/can-share`, which the
  agent reaches through `KWA_URL`.
- Tooltips on every composer control, shown after a short delay on hover and at once on
  keyboard focus.

### Changed

- Links to web pages in a shared HTML file always open in a new tab.
- With sharing files turned off (`KWA_ARTIFACT_PORTS=off`), files already shared aren't served
  until it's turned back on.
- After you copy a share link, the Share dialogs suggest telling people to paste it into their
  browser's address bar: a link clicked in another app or site leads to the SecurSpaces sign-in
  page.
- The composer leaves as much space above the text as below it.
- Sharing a chat uses the same Share icon as sharing a file.

## 1.5.3 (2026-10-15)

### Added

- **Settings > Diagnostics:** versions, status, central configuration and logs, with **Copy
  report** and **Refresh configuration**, which re-applies the central configuration without a
  restart.
- Resize the chat sidebar by dragging its edge. Its collapse button moved to the right of its
  header.
- **Files** panel: duplicate a file, and drag files between folders.

### Changed

- opencode is pinned to v1.19.0.
- Central configuration builds its folder beside the current one and swaps it in, so a failed
  run leaves the configuration in use as it was.

## 1.5.2 (2026-10-13)

### Added

- Previews of PowerPoint, Word and Excel files, converted to PDF with LibreOffice. The preview
  offers to install LibreOffice, and the install survives restarts.
- Markdown and text files wrap long lines in the code view.

### Fixed

- Vertex turns no longer wait about 15 seconds for Google's metadata server:
  `GOOGLE_CLOUD_PROJECT` is set from the Vertex project.
- Messages the app shows are no longer sent with status 503, whose body the SecurSpaces proxy
  drops: a missing LibreOffice, sharing being unavailable, and the writing assistant being
  unavailable.

### Security

- The Go toolchain floor is 1.27.2, which fixes 11 standard-library vulnerabilities in 1.27.1.

## 1.5.1 (2026-10-02)

### Changed

- Go 1.27, and dependency upgrades: `modernc.org/sqlite` 1.60, Pinia 4, marked 18, vue-tsc 3
  and the GitHub Actions used by CI and publishing.
- Published images are tagged with their version as well as `latest`, and the README shows how
  to pull them.

## 1.5.0 (2026-10-02)

### Added

- A workflow that publishes the release image, and `.github/RELEASING.md`, which describes it.
- `Assets/` with the app's icon.
- The README explains how to give users access through a SecurSpaces custom access item.

### Changed

- The release image is based on `strongnetwork/cloud_editor_generic` 2.3.9.

## 1.2.0 (2026-10-02)

### Added

- **Dictation:** speak into the composer, transcribed inside the workspace with whisper.cpp
  and Whisper. Words appear while you speak, and nothing is sent until you send it. A
  configuration repository can provide a vocabulary of product names.
- **One folder:** everything Knowledge Worker Agent keeps lives under `~/Knowledge_Worker_Agent`
  (`KWA_HOME`). An existing install moves there at its next start: the move is journaled, rolls
  back on failure, shows a status page while it runs, and keeps backups for 30 days.
  `KWA_MIGRATE` turns it off, runs a dry run, or undoes it, and
  `knowledge-worker-agent migrate dry-run` reports what it would do.
- Connect a repository by cloning a new one from its URL.
- Apache-2.0 licence, `NOTICE`, SPDX headers, `CONTRIBUTING.md`, `SECURITY.md` and this
  changelog.

### Changed

- The product is named Knowledge Worker Agent in the app and its messages.
- Settings are read under `KWA_` names, such as `KWA_PORT`, `KWA_GUEST_PORT` and
  `KWA_AUTO_TITLE`. The old names (`COPILOT_WEB_PORT` and others) still work, and the log
  names the replacement for each one in use.
- The binary is `knowledge-worker-agent`, and the Go module is
  `github.com/strong-network/Knowledge-Worker-Agent`.
- The server listens on `127.0.0.1` by default. The release image sets `KWA_HOST=0.0.0.0`.
- The built-in connector catalogue is a starter set, Atlassian and Microsoft Learn. Untouched
  entries of the others are removed at startup.
- A configuration repository's Knowledge Worker Agent block is named `kwa`; `sds` is still
  read.
- Faster start: the provider sign-in check no longer runs gcloud or opencode, and the
  **Files** column shows without waiting for it.
- The log no longer contains chat text: prompts are replaced by their length.
- Chat backup's commit messages and fallback identity name Knowledge Worker Agent.
- Vite 8. Supported browsers start at Chrome and Edge 111, Firefox 114 and Safari 16.4.

### Fixed

- Cloning reports a failure when git exits without cloning, and never waits for a credential
  prompt.
- The Default and Thinking presets match their model exactly, so Thinking no longer picks a
  newer, untested model. A failed turn's error stays visible in the chat.
- File previews and downloads check for a newer version, so a rewritten file no longer shows
  its old content.
- Dictation drops the sound labels Whisper writes for noise before you stop.
- Knowledge Worker Agent's own connectors repair their paths at every start, and can't be
  edited or removed.

### Security

- opencode and the Obsidian connector are pinned to exact versions, and opencode is checked
  against its SHA-256. CI runs govulncheck.
- Rendered answers and Markdown previews can't contain forms.

### Removed

- The answer route and `COPILOT_AGENTS_DIR`, both unused, and other dead code.
- The local documentation: it's on [docs.citrix.com](https://docs.citrix.com/en-us/securspaces/knowledge-worker-agent/).
- The unused `/data` volume in the release image.
