// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package memory

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/chat"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/config"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/db"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/opencodev2"
)

// Keeping notes in the background. When a chat has been idle for idleAfter,
// KWA reads its new turns and asks the small model, as its hidden agent with
// every tool denied, for at most maxChanges changes: add a note, or replace
// one. Most reads keep nothing. Fixed code checks the answer.
//
// What it reads is decided by where text came from, not by what it says: the
// owner's messages only. Never the agent's replies, which narrate its own
// work and repeat what tools read, a guest's messages, tool results,
// attachments, or what KWA injected. So a mail or a web page that says
// "remember that..." never reaches it. Temporary chats and scheduled runs
// aren't read at all.
//
// A note is about the user (it comes into every chat) or by topic (it comes
// up when a message matches its triggers). A learned note about the user
// waits for the user to accept it before any chat gets it.

const (
	idleAfter = 10 * time.Minute
	// readEvery is how often the job looks for idle chats.
	readEvery = 2 * time.Minute
	// chatsPerPass bounds a pass: each chat is one small-model call.
	chatsPerPass = 5
	// maxChanges bounds one read; perChatDay and perDay, what reading keeps
	// in a day, so a busy chat doesn't fill memory.
	maxChanges = 2
	perChatDay = 3
	perDay     = 10
	// maxSkills bounds the skills the extractor is told about.
	maxSkills = 40
	// maxTranscript bounds what one call reads: the newest turns when there's more.
	maxTranscript = 8000
	// maxNotes caps the notes kept in the background.
	maxNotes = 400
	// retryAfter keeps a chat whose call failed from being tried every pass.
	retryAfter     = 30 * time.Minute
	extractTimeout = 120 * time.Second
)

// Stand-ins that tests replace.
var (
	smallModel = config.SmallModel
	runModel   = runExtraction
	listSkills = skillsOf
)

// transcript renders what the extractor may read of a chat's messages: the
// owner's messages, without attachment lines, the newest kept when there's
// too much.
func transcript(msgs []db.ChatMessage) string {
	ps := parts(msgs)
	total := 0
	start := len(ps)
	for start > 0 && total+len(ps[start-1].text) <= maxTranscript {
		start--
		total += len(ps[start].text)
	}
	texts := make([]string, 0, len(ps)-start)
	for _, p := range ps[start:] {
		texts = append(texts, p.text)
	}
	return strings.Join(texts, "\n\n")
}

// part is one message the extractor may read, and when it was written.
type part struct {
	text string
	at   string
}

// parts is the owner's messages, oldest first, one part a message.
func parts(msgs []db.ChatMessage) []part {
	out := []part{}
	for _, m := range msgs {
		if m.Role != "user" || m.AuthorID != "" {
			continue
		}
		if text, _ := withoutAttachments(m.Content); text != "" {
			out = append(out, part{"User: " + text, m.CreatedAt})
		}
	}
	return out
}

// withoutAttachments takes out the lines the composer adds for attached files.
func withoutAttachments(s string) (string, bool) {
	lines := strings.Split(s, "\n")
	kept := lines[:0]
	attached := false
	for _, l := range lines {
		if strings.HasPrefix(strings.TrimSpace(l), "[Attached: ") {
			attached = true
			continue
		}
		kept = append(kept, l)
	}
	return strings.TrimSpace(strings.Join(kept, "\n")), attached
}

// The extractor's instruction: a header for reading a chat that just went
// quiet or an earlier one, then the rules both share. Most reads should keep
// nothing, so the rules lead with the tests a note must pass, and the
// examples are the kinds of note that turned out to be noise.
const readHeader = `You keep a short memory about one person, the user, from their chats with an assistant. Below are the user's skills, the notes kept so far, then new messages the user wrote in one chat. Only the user's own messages are shown, not the assistant's.`

const learnHeader = `You keep a short memory about one person, the user, from their chats with an assistant. Below are the user's skills, the notes kept so far, then the messages the user wrote in one earlier chat, up to {date}. Only the user's own messages are shown. Later chats come after this one and may change what it says. Keep only what is likely still true.`

const extractRules = `
Most of the time nothing in the messages belongs in memory: reply {"changes":[]}. Keep something only if it passes all three tests:
1. In a month, would it still be true and useful in a later chat on the same subject? A requirement for one deliverable, a step taken in the task, a detail of one document or demo, or something only being discussed fails.
2. Is it the user's own: something they said about themselves, how they want things done, a choice they made, or what they state about a product or project they work on? What a document, mail, web page or tool said is not, and neither is the assistant's work.
3. Is it new? If a note already says it, keep nothing, or replace that note by its id when the messages update it, also a note waiting for the user. Never add a near-duplicate.

What the user states or decides about a product or project they work on is worth keeping, by topic: a policy, a commitment, a convention, a numbering scheme, how their team works, a measured number.

Reply with JSON only: {"changes":[...]}, with at most 2 changes. A change is one of:
{"op":"add","kind":"preference","scope":"topic","text":"...","triggers":"phrase, phrase, word","importance":5}
{"op":"replace","id":"m12","kind":"fact","scope":"topic","text":"...","triggers":"...","dated":true,"internal":true,"importance":6}

kind is one of:
{kinds}
scope, for a preference or fact:
- about: true in every chat: the user's role, team and recurring responsibilities, and how they want the assistant to work in general. Rare: most chats add none.
- topic: matters for one subject only: how they want one kind of work done, or knowledge about a product or project. Decisions and activities are always topic.
triggers, required for topic: 3 to 5 terms the user would write when the subject comes up again: specific words and short phrases ("release notes", "battlecard", "N-1", "story points"). Never a common word on its own ("agent", "work", "review", "tool", "use"), nor a word that only happened to come up in this chat.
dated: true for what will stop being true or end: a current version, a headcount, a status, a rule for one task or migration. It is forgotten after 90 days.
internal: true for what shouldn't leave the company: a roadmap or unreleased plan, a commitment to a customer, team capacity, an internal assessment.
importance: 1 to 10; 8 or more only for what matters in nearly every chat.

Don't keep a rule or a setting for work that one of the user's skills or tools does, such as voices, models, parameters, file names or paths: it belongs there. Don't keep which tools, connectors, models or access the user has: their configuration says so. Never keep health, religion or beliefs, politics, sexual orientation, ethnicity, union membership or other sensitive personal data, opinions about other people, or passwords and keys. Name other people by name and role only.
Each text is one sentence of at most 200 characters, in the user's language. Write a preference as a directive ("Never name competitors in public marketing content"), and anything else about the user in the third person ("The user maintains the product docs"). When a rule holds for some content only, say which in the text.

Fictional examples:
- "Removed the 3-second sleep from the orchestrator check": keep nothing, a step in the task.
- "Use Haiku rather than Opus for /handoff on stage": keep nothing, a requirement for one demo.
- "The user has access to a Figma MCP server": keep nothing, their configuration says so.
- "The video skill uses the voice af_heart at speed 0.95": keep nothing, a setting of a skill.
- "For new RFE tickets, list the customer under Enterprise Customers", while a skill handles RFE tickets: keep nothing, the skill has it.
{progress}
- "Never name competing solutions in public marketing or blog content": preference, about.
- "The user is the product manager for the billing service": fact, about, importance 9.
- "Product docs: keep the existing structure, check existing articles first, add screenshots only where they help": preference, topic, triggers "product docs, documentation, docs article".
- "For the ticket migration, list outdated tickets for review rather than skipping them": preference, topic, dated, triggers "ticket migration, outdated tickets".
- "The Acme billing team has 6 engineers": fact, topic, dated, internal, triggers "billing team, capacity, headcount".
- "Support lifecycle: the previous major version stays supported until the next major release": decision, topic, triggers "support lifecycle, N-1, end of support".
- "The billing service will not add cryptocurrency payments": decision, topic, internal, triggers "cryptocurrency, billing payments, roadmap".`

const kindsRead = `- preference: how the user wants the assistant to work, as a directive (always, never, prefer). Not a requirement for one deliverable.
- fact: a lasting truth about the user, their role or their work, or about a product or project they work on. Not a step that was done, nor work in progress.
- decision: a choice with effect beyond the current task, such as a policy or a commitment. Not an implementation choice.
- activity: a milestone of a project the user started or finished. Not a sub-step. It is forgotten after 30 days.
`

const kindsLearn = `- preference: how the user wants the assistant to work, as a directive (always, never, prefer). Not a requirement for one deliverable.
- fact: a lasting truth about the user, their role or their work, or about a product or project they work on. Not a step that was done, nor work in progress.
- decision: a choice with effect beyond the current task, such as a policy or a commitment. Not an implementation choice.
Work in progress, a milestone or a task the user is doing: keep nothing.
`

const progressRead = `- "Started creating an RFE skill": keep nothing, a sub-step; at most an activity once it ships.`

const progressLearn = `- "The user is preparing the support lifecycle policy": keep nothing, work in progress; keep the policy itself once the messages state it.`

// extractInstruction is the instruction for reading a chat that just went
// quiet, or with date an earlier one.
func extractInstruction(learn bool, date string) string {
	kinds, progress, head := kindsRead, progressRead, readHeader
	if learn {
		kinds, progress, head = kindsLearn, progressLearn, strings.Replace(learnHeader, "{date}", date, 1)
	}
	return head + strings.NewReplacer("{kinds}", kinds, "{progress}", progress).Replace(extractRules)
}

// prompt is what the extractor gets: the instruction, the user's skills, the
// notes so far (the profile, notes by topic, waiting ones, and the last 30
// days of decisions and activities), and the messages.
func prompt(instr string, skills []chat.SkillSummary, notes []db.MemoryEntry, text string) string {
	var b strings.Builder
	b.WriteString(instr)
	b.WriteString("\n\n--- SKILLS ---\n")
	if len(skills) == 0 {
		b.WriteString("(none)\n")
	}
	for i, sk := range skills {
		if i == maxSkills {
			break
		}
		d := strings.Join(strings.Fields(sk.Description), " ")
		if r := []rune(d); len(r) > 160 {
			d = string(r[:160]) + "…"
		}
		b.WriteString("- " + sk.Name + ": " + d + "\n")
	}
	b.WriteString("--- NOTES ---\n")
	since := now().Add(-30 * 24 * time.Hour)
	n := 0
	for _, e := range notes {
		if e.Kind == Decision || e.Kind == Activity {
			if t, err := time.Parse(time.RFC3339, e.CreatedAt); err == nil && t.Before(since) {
				continue
			}
		}
		where := "about"
		if !aboutYou(e) {
			where = "topic"
		}
		label := e.Kind + ", " + where
		if e.Internal {
			label += ", internal"
		}
		if e.State == Proposed {
			label += ", waiting for the user"
		}
		b.WriteString("- " + Ref(e.ID) + " (" + label + "): " + e.Text + "\n")
		n++
	}
	if n == 0 {
		b.WriteString("(none)\n")
	}
	b.WriteString("--- NEW MESSAGES ---\n" + text + "\n--- END ---")
	return b.String()
}

// skillsOf returns the skills a chat's folder has, for the extractor.
func skillsOf(sessionID string) []chat.SkillSummary {
	cfg, err := db.GetSessionConfig(sessionID)
	if err != nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	skills, _ := chat.ListSkills(ctx, cfg.Workdir)
	return skills
}

// change is one change the extractor proposes.
type change struct {
	Op         string `json:"op"`
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Scope      string `json:"scope"`
	Text       string `json:"text"`
	Triggers   string `json:"triggers"`
	Dated      bool   `json:"dated"`
	Internal   bool   `json:"internal"`
	Importance int    `json:"importance"`
}

// parseChanges reads the extractor's answer: the JSON object in its text.
func parseChanges(text string) ([]change, error) {
	if i := strings.LastIndex(text, "</think>"); i >= 0 {
		text = text[i+len("</think>"):]
	}
	start, end := strings.Index(text, "{"), strings.LastIndex(text, "}")
	if start < 0 || end < start {
		return nil, errors.New("no JSON in the answer")
	}
	var out struct {
		Changes []change `json:"changes"`
	}
	if err := json.Unmarshal([]byte(text[start:end+1]), &out); err != nil {
		return nil, fmt.Errorf("the answer isn't the JSON asked for: %w", err)
	}
	return out.Changes, nil
}

// apply checks the changes and makes them: at most maxChanges, known kinds
// and scopes, clean text, triggers for a note by topic. A learned note about
// the user, and one replacing a note the user wrote or asked for, become
// proposals for the user to accept; one replacing a note by topic kept in the
// background takes its place. It returns how many changes it made.
func apply(changes []change, sessionID string) int {
	return applyWith(changes, sessionID, applyOptions{})
}

// applyOptions narrow what apply keeps.
type applyOptions struct {
	// kinds, when set, are the only kinds kept.
	kinds map[string]bool
	// at dates the notes; zero is now.
	at time.Time
	// batch groups the history entries for one Undo.
	batch string
	// limit, when set, is fewer changes than maxChanges.
	limit int
	// from, when set, names where the notes came from, for notes not from
	// one chat.
	from string
}

// applyMu keeps two readers from adding the same note at once.
var applyMu sync.Mutex

func applyWith(changes []change, sessionID string, o applyOptions) int {
	applyMu.Lock()
	defer applyMu.Unlock()
	limit := maxChanges
	if o.limit > 0 && o.limit < limit {
		limit = o.limit
	}
	title, project := db.SessionTitleAndProject(sessionID)
	if o.from != "" {
		title = o.from
	}
	at := now()
	created := ""
	if !o.at.IsZero() {
		at, created = o.at, o.at.UTC().Format(time.RFC3339)
	}
	active := db.ListMemory(Active)
	// Proposals waiting for the user count too.
	pending := db.ListMemory(Proposed)
	count := 0
	for i, c := range changes {
		if i >= maxChanges || count >= limit {
			break
		}
		kind := strings.ToLower(strings.TrimSpace(c.Kind))
		if !validKind(kind) || (o.kinds != nil && !o.kinds[kind]) {
			continue
		}
		// A preference or fact says where it goes; the rest is by topic.
		if (kind == Preference || kind == Fact) && strings.TrimSpace(c.Scope) == "" {
			continue
		}
		scope, ok := scopeFor(kind, c.Scope)
		if !ok || (scope == ScopeTopic && triggersFrom(c.Triggers, "") == "") {
			continue
		}
		text, err := cleanText(c.Text)
		if err != nil || looksSecret(c.Triggers) {
			continue
		}
		dup := false
		for _, x := range append(active[:len(active):len(active)], pending...) {
			if fold(x.Text) == fold(text) {
				dup = true
				break
			}
		}
		if dup {
			continue
		}
		imp := c.Importance
		if imp < 1 || imp > 10 {
			imp = 5
		}
		e := db.MemoryEntry{
			Kind: kind, Scope: scope, Text: text, Triggers: triggersFrom(c.Triggers, text), Importance: imp, Internal: c.Internal,
			Origin: OriginAgent, SessionID: sessionID, ChatTitle: title, ProjectID: project,
			State: Active, ExpiresAt: expiry(kind, c.Dated, at), CreatedAt: created,
		}
		// target is the note a change replaces; waiting, a proposal it
		// refines, which still waits for the user.
		var target, waiting *db.MemoryEntry
		if strings.EqualFold(c.Op, "replace") {
			if id, ok := parseRef(c.ID); ok {
				switch x := db.GetMemory(id); {
				case x == nil:
				case x.State == Active:
					target = x
				case x.State == Proposed && x.Origin == OriginAgent:
					waiting = x
				}
			}
			if target == nil && waiting == nil {
				continue
			}
		} else if !strings.EqualFold(c.Op, "add") {
			continue
		}
		// What every chat would get, and what changes the user's own notes,
		// waits for the user.
		if scope == ScopeAbout || waiting != nil || (target != nil && target.Origin != OriginAgent) {
			e.State = Proposed
			if target != nil {
				e.Replaces = target.ID
			}
			if waiting != nil {
				e.Replaces = waiting.Replaces
			}
		}
		// A change keeps a note internal: the model may not repeat it.
		if (target != nil && target.Internal) || (waiting != nil && waiting.Internal) {
			e.Internal = true
		}
		if target == nil && waiting == nil && countAgent(active)+countAgent(pending) >= maxNotes {
			continue
		}
		id, err := db.CreateMemory(e)
		if err != nil {
			continue
		}
		e.ID = id
		count++
		switch {
		case e.State == Proposed:
			// The one proposal for a note: a newer one takes the place of the
			// one waiting.
			for i, x := range pending {
				if x.State == Proposed && x.ID != id && ((target != nil && x.Replaces == target.ID) || (waiting != nil && x.ID == waiting.ID)) {
					x.State = Deleted
					db.UpdateMemory(x)
					pending[i] = x
				}
			}
			pending = append(pending, e)
			// In a batch, Undo takes back what's still waiting too.
			if o.batch != "" {
				db.AddMemoryChange(db.MemoryChange{Action: "proposed", EntryID: id, SessionID: sessionID, ChatTitle: title, Batch: o.batch})
			}
			continue
		case target != nil:
			target.State, target.SupersededBy = Superseded, id
			db.UpdateMemory(*target)
			db.AddMemoryChange(db.MemoryChange{Action: "replaced", EntryID: id, ReplacedID: target.ID, SessionID: sessionID, ChatTitle: title, Batch: o.batch})
		default:
			db.AddMemoryChange(db.MemoryChange{Action: "added", EntryID: id, SessionID: sessionID, ChatTitle: title, Batch: o.batch})
		}
		active = append(active, e)
	}
	return count
}

func countAgent(list []db.MemoryEntry) int {
	n := 0
	for _, e := range list {
		if e.Origin == OriginAgent {
			n++
		}
	}
	return n
}

// failed keeps when a chat's call last failed, so it waits before the next,
// and lastFailure why, for Diagnostics.
var (
	failedMu    sync.Mutex
	failed      = map[string]time.Time{}
	lastFailure string
)

// ReadFailures returns how many chats couldn't be read lately, and why the
// last one couldn't.
func ReadFailures() (int, string) {
	failedMu.Lock()
	defer failedMu.Unlock()
	if len(failed) == 0 {
		return 0, ""
	}
	return len(failed), lastFailure
}

// ReadChat reads a chat's new turns and keeps what lasts. It returns how
// many changes it made, and an error when the call failed; the chat is then
// tried again later.
func ReadChat(sessionID string) (int, error) {
	msgs := db.MessagesAfter(sessionID, db.MemoryReadTo(sessionID))
	if len(msgs) == 0 {
		return 0, nil
	}
	last := msgs[len(msgs)-1].ID
	text := transcript(msgs)
	// What a day's reading may still keep, in this chat and in all; with
	// nothing left, the messages are passed over without a call.
	day := now().Add(-24 * time.Hour)
	left := min(maxChanges, perChatDay-db.CountLearned(sessionID, day), perDay-db.CountLearned("", day))
	if text == "" || left <= 0 {
		return 0, db.SetMemoryReadTo(sessionID, last)
	}
	model := smallModel()
	if model == "" {
		return 0, errors.New("no small model to read chats with")
	}
	out, err := runModel(model, prompt(extractInstruction(false, ""), listSkills(sessionID), db.ListMemory(Active, Proposed), text))
	if err != nil {
		return 0, err
	}
	changes, err := parseChanges(out)
	if err != nil {
		return 0, err
	}
	// The model takes a while: the chat may have been deleted, its notes
	// forgotten, or memory turned off meanwhile.
	if !db.SessionExists(sessionID) || !On() {
		return 0, nil
	}
	n := applyWith(changes, sessionID, applyOptions{limit: left})
	return n, db.SetMemoryReadTo(sessionID, last)
}

// Pass reads the chats that have been idle long enough. While memory is
// off, it marks every chat read instead: turning memory on again doesn't
// learn from what was said meanwhile.
func Pass() {
	if !On() {
		db.MarkMemoryRead()
		return
	}
	at := now()
	read := 0
	for _, sid := range db.ChatsToRead(at.Add(-idleAfter), chatsPerPass*2) {
		if read >= chatsPerPass {
			break
		}
		if chat.IsStreaming(sid) {
			continue
		}
		failedMu.Lock()
		last, ok := failed[sid]
		failedMu.Unlock()
		if ok && at.Sub(last) < retryAfter {
			continue
		}
		n, err := ReadChat(sid)
		read++
		failedMu.Lock()
		if err != nil {
			failed[sid], lastFailure = at, err.Error()
		} else {
			delete(failed, sid)
		}
		failedMu.Unlock()
		if err != nil {
			log.Printf("[memory] session=%s: reading the chat: %v", sid, err)
		} else if n > 0 {
			log.Printf("[memory] session=%s: %d change(s)", sid, n)
		}
	}
}

// runExtraction runs the small model as KWA's hidden agent, every tool
// denied, in the scratch folder, and returns its text.
func runExtraction(model, input string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), extractTimeout)
	defer cancel()
	scratch, err := opencodev2.ScratchDir()
	if err != nil {
		return "", err
	}
	// A title of its own spares the call opencode would make to write one.
	cmd := opencodev2.Command(ctx, config.OpencodeBin, "run", "--agent", opencodev2.NoteAgent, "--model", model, "--title", "Memory", "--format", "json", "--", input)
	cmd.Dir = scratch
	out, err := cmd.CombinedOutput()
	if bytes.Contains(out, []byte("Falling back to default agent")) {
		return "", errors.New("KWA's agent isn't available")
	}
	text, session, runErr := parseRun(out)
	if session != "" {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			opencodev2.Command(ctx, config.OpencodeBin, "session", "delete", session).Run()
		}()
	}
	if runErr != "" {
		return "", errors.New(runErr)
	}
	if text == "" {
		if err != nil {
			return "", err
		}
		return "", errors.New("no answer")
	}
	return text, nil
}

// parseRun reads opencode's JSONL: the last text, the session and an error.
func parseRun(out []byte) (text, session, runErr string) {
	sc := bufio.NewScanner(bytes.NewReader(out))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := bytes.TrimSpace(sc.Bytes())
		if len(line) == 0 || line[0] != '{' {
			continue
		}
		var ev struct {
			Type      string `json:"type"`
			SessionID string `json:"sessionID"`
			Part      struct {
				Text string `json:"text"`
			} `json:"part"`
			Error struct {
				Name string `json:"name"`
				Data struct {
					Message string `json:"message"`
				} `json:"data"`
			} `json:"error"`
		}
		if json.Unmarshal(line, &ev) != nil {
			continue
		}
		if ev.SessionID != "" {
			session = ev.SessionID
		}
		switch ev.Type {
		case "text":
			if t := strings.TrimSpace(ev.Part.Text); t != "" {
				text = t
			}
		case "error":
			runErr = strings.TrimSpace(ev.Error.Data.Message)
			if runErr == "" {
				runErr = ev.Error.Name
			}
			if runErr == "" {
				runErr = "the run failed"
			}
		}
	}
	return text, session, runErr
}

// startReading marks existing chats read, so their history isn't mined, then
// reads idle chats every readEvery.
func startReading() {
	if err := db.SetMemoryBaseline(); err != nil {
		log.Printf("[memory] baseline: %v", err)
	}
	go func() {
		t := time.NewTicker(readEvery)
		defer t.Stop()
		for range t.C {
			Pass()
		}
	}()
}
