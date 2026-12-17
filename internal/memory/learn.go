// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package memory

// Learning from past chats: once, when the user starts it, memory reads the
// owner's messages of the last 30 days that it marked read without reading,
// because they're from before it read chats, and keeps what still holds. It
// reads the chats least recently written in first, so later ones update
// earlier ones, and a long chat in pieces. It keeps preferences, facts and
// decisions, dated by their chat, at most learnMaxNotes in all, and the
// history lists them as one change, which Undo takes back at once, with the
// notes about the user still waiting for the user. The same rules as reading
// idle chats apply: the user's messages only, no temporary chats or
// scheduled runs.

import (
	"encoding/json"
	"errors"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/chat"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/config"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/db"
)

const (
	learnDays     = 30
	learnMaxNotes = 30
	// learnFailures in a row stop it: the model is unavailable.
	learnFailures = 3
	// learnedKey records the import that finished: when, and its batch.
	learnedKey = "memory_learned"
)

var learnKinds = map[string]bool{Preference: true, Fact: true, Decision: true}

// LearnStatus is the import as the page shows it.
type LearnStatus struct {
	// State is "" (not started here), running, done or failed.
	State string `json:"state"`
	Chats int    `json:"chats,omitempty"`
	Read  int    `json:"read,omitempty"`
	Notes int    `json:"notes,omitempty"`
	Error string `json:"error,omitempty"`
	// DoneAt is when an import finished, kept across restarts.
	DoneAt string `json:"done_at,omitempty"`
	// Offered: it can start, with Days of chats to read.
	Offered bool `json:"offered"`
	Days    int  `json:"days"`
}

type learned struct {
	At    string `json:"at"`
	Batch string `json:"batch"`
}

var (
	learnMu sync.Mutex
	learn   LearnStatus
)

func learnedRecord() (learned, bool) {
	v, ok := db.GetAppMeta(learnedKey)
	if !ok || v == "" {
		return learned{}, false
	}
	var l learned
	return l, json.Unmarshal([]byte(v), &l) == nil
}

func learnSince() time.Time { return now().Add(-learnDays * 24 * time.Hour) }

// Learning returns the import's status.
func Learning() LearnStatus {
	learnMu.Lock()
	st := learn
	learnMu.Unlock()
	st.Days = learnDays
	if l, ok := learnedRecord(); ok {
		st.DoneAt = l.At
	}
	st.Offered = st.State != "running" && st.DoneAt == "" && On() && len(db.MemoryImportChats(learnSince())) > 0
	return st
}

// StartLearning starts the import in the background.
func StartLearning() error {
	if !On() {
		return errors.New("memory is off")
	}
	if _, done := learnedRecord(); done {
		return errors.New("KWA has already learned from your past chats")
	}
	model := smallModel()
	if model == "" {
		return errors.New("there's no small model to read chats with")
	}
	learnMu.Lock()
	defer learnMu.Unlock()
	if learn.State == "running" {
		return errors.New("KWA is already learning from your past chats")
	}
	since := learnSince()
	chats := db.MemoryImportChats(since)
	if len(chats) == 0 {
		return errors.New("there are no chats to learn from")
	}
	learn = LearnStatus{State: "running", Chats: len(chats)}
	batch := "learn-" + chat.NewUUID()
	go runLearning(model, chats, since, batch)
	return nil
}

func runLearning(model string, chats []string, since time.Time, batch string) {
	notes, failures := 0, 0
	for _, sid := range chats {
		if !On() {
			endLearning("failed", "Memory was turned off.", notes)
			return
		}
		n, failed, err := learnChat(model, sid, since, batch, learnMaxNotes-notes)
		notes += n
		if err != nil {
			log.Printf("[memory] learning from session=%s: %v", sid, err)
		}
		if failed {
			failures++
		} else {
			failures = 0
		}
		learnMu.Lock()
		learn.Read++
		learn.Notes = notes
		learnMu.Unlock()
		if failures >= learnFailures {
			endLearning("failed", "The model didn't answer: "+shortError(err), notes)
			return
		}
		if notes >= learnMaxNotes {
			break
		}
	}
	if notes < learnMaxNotes && On() {
		n, err := learnResponsibilities(model, batch, min(maxResponsibilities, learnMaxNotes-notes))
		if err != nil {
			log.Printf("[memory] learning recurring responsibilities: %v", err)
		}
		notes += n
	}
	b, _ := json.Marshal(learned{At: now().UTC().Format(time.RFC3339), Batch: batch})
	db.SetAppMeta(learnedKey, string(b))
	log.Printf("[memory] learned %d note(s) from %d chat(s)", notes, len(chats))
	endLearning("done", "", notes)
}

func endLearning(state, msg string, notes int) {
	learnMu.Lock()
	learn.State, learn.Error, learn.Notes = state, msg, notes
	learnMu.Unlock()
}

func shortError(err error) string {
	if err == nil {
		return "no answer"
	}
	s := strings.Join(strings.Fields(err.Error()), " ")
	if len(s) > 160 {
		s = s[:160] + "…"
	}
	return s
}

// learnChat reads a chat's messages that memory never read, piece by piece.
// failed is true when no piece could be read.
func learnChat(model, sid string, since time.Time, batch string, left int) (n int, failed bool, err error) {
	var msgs []db.ChatMessage
	tools := db.TurnTools(sid)
	// Past the read mark is the background reader's.
	readTo := db.MemoryReadTo(sid)
	for _, m := range db.GetMessages(sid) {
		if m.ID > readTo {
			break
		}
		t, perr := time.Parse(time.RFC3339, m.CreatedAt)
		if perr != nil || t.Before(since) {
			continue
		}
		if _, recorded := tools[m.TurnID]; m.TurnID != "" && recorded {
			continue
		}
		msgs = append(msgs, m)
	}
	pieces := chunks(parts(msgs))
	skills := listSkills(sid)
	ok := 0
	// A long chat keeps no more than a busy one does in a day.
	for _, p := range pieces {
		if n >= left || n >= perChatDay {
			break
		}
		at, _ := time.Parse(time.RFC3339, p.at)
		var out string
		out, err = runModel(model, prompt(extractInstruction(true, at.Format("2 January 2006")), skills, db.ListMemory(Active, Proposed), p.text))
		if err != nil {
			continue
		}
		var changes []change
		if changes, err = parseChanges(out); err != nil {
			continue
		}
		ok++
		if !db.SessionExists(sid) || !On() {
			return n, false, nil
		}
		n += applyWith(changes, sid, applyOptions{kinds: learnKinds, at: at, batch: batch, limit: min(maxChanges, left-n, perChatDay-n)})
	}
	return n, len(pieces) > 0 && ok == 0, err
}

// chunks splits parts into pieces of at most maxTranscript characters, in
// order, each dated by its last part. A part longer than that keeps its start.
func chunks(ps []part) []part {
	var out []part
	var b strings.Builder
	at := ""
	flush := func() {
		if b.Len() > 0 {
			out = append(out, part{b.String(), at})
			b.Reset()
		}
	}
	for _, p := range ps {
		text := p.text
		if len(text) > maxTranscript {
			text = strings.ToValidUTF8(text[:maxTranscript-3], "") + "…"
		}
		if b.Len() > 0 && b.Len()+2+len(text) > maxTranscript {
			flush()
		}
		if b.Len() > 0 {
			b.WriteString("\n\n")
		}
		b.WriteString(text)
		at = p.at
	}
	flush()
	return out
}

// Recurring responsibilities: each chat is read on its own, so what the user
// does again and again, such as a report they write each month, shows only
// across chats. Once the chats are read, one more call reads the names of
// the chats of the last 30 days and proposes at most maxResponsibilities
// notes about the user, which wait for the user like any other.
const (
	maxResponsibilities = 3
	maxTitles           = 150
	// responsibilitiesFrom is where those notes say they came from.
	responsibilitiesFrom = "your recent chats"
)

const responsibilitiesInstruction = `You keep a short memory about one person, the user, from their chats with an assistant. Below are the notes kept so far, then the names of the user's chats of the last 30 days, newest first.

From the names, find at most 3 of the user's recurring responsibilities: a kind of work they do in 2 or more chats, such as a report they write, documentation they maintain, a kind of deliverable they make, or an area they own. Keep only what the names clearly show, and nothing a note already says. Most names are one-off tasks: keep nothing for those.

Reply with JSON only: {"changes":[...]}, each change {"op":"add","kind":"fact","scope":"about","text":"...","importance":7}. Each text is one sentence of at most 200 characters, in the user's language and the third person ("The user writes the monthly market report"). Reply {"changes":[]} when nothing recurs.`

// learnResponsibilities proposes the user's recurring responsibilities from
// their chats' names.
func learnResponsibilities(model, batch string, limit int) (int, error) {
	unnamed := config.DefaultSessionConfig().Label
	titles := []string{}
	for _, t := range db.ChatTitlesSince(learnSince(), maxTitles) {
		if t = strings.Join(strings.Fields(t), " "); t != "" && t != unnamed {
			titles = append(titles, t)
		}
	}
	if len(titles) < 2 || limit <= 0 {
		return 0, nil
	}
	var b strings.Builder
	b.WriteString(responsibilitiesInstruction + "\n\n--- NOTES ---\n")
	notes := db.ListMemory(Active, Proposed)
	for _, e := range notes {
		b.WriteString("- " + e.Text + "\n")
	}
	if len(notes) == 0 {
		b.WriteString("(none)\n")
	}
	b.WriteString("--- CHATS ---\n")
	for _, t := range titles {
		b.WriteString("- " + t + "\n")
	}
	b.WriteString("--- END ---")
	out, err := runModel(model, b.String())
	if err != nil {
		return 0, err
	}
	changes, err := parseChanges(out)
	if err != nil {
		return 0, err
	}
	// Only new notes about the user, which wait for the user.
	kept := []change{}
	for _, c := range changes {
		if strings.EqualFold(c.Op, "add") {
			c.Kind, c.Scope, c.Dated, c.Internal = Fact, ScopeAbout, false, false
			kept = append(kept, c)
		}
	}
	if !On() {
		return 0, nil
	}
	return applyWith(kept, "", applyOptions{kinds: map[string]bool{Fact: true}, batch: batch, limit: limit, from: responsibilitiesFrom}), nil
}
