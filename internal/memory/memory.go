// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

// Package memory keeps short notes about the user, so the agent doesn't have
// to be told the same things again: preferences and facts (the profile, sent
// when a chat starts), decisions and activities (sent when a message calls
// for them, or found by search). The agent keeps one when the user asks, and
// a background job reads idle chats for more (extract.go); the user sees,
// edits and deletes every note. Notes go into a chat a little at a time,
// never all at once (context.go).
package memory

import (
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/chat"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/db"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/diagnostics"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/env"
)

// Kinds.
const (
	Preference = "preference"
	Fact       = "fact"
	Decision   = "decision"
	Activity   = "activity"
)

// Origins: who kept a note. Set by the route, never by text the model wrote.
const (
	OriginUser  = "user"
	OriginAsked = "asked"
	OriginAgent = "agent"
)

// Scopes: where a preference or fact comes into chats. About you comes with
// the profile, in every chat; by topic, when a message matches its triggers.
// Decisions and activities are always by topic.
const (
	ScopeAbout = "about"
	ScopeTopic = "topic"
)

// scopeFor is where a note of kind goes when scope is asked for: "about"
// when scope is empty. ok is false for a scope that isn't one.
func scopeFor(kind, scope string) (string, bool) {
	scope = strings.ToLower(strings.TrimSpace(scope))
	if kind == Decision || kind == Activity {
		return ScopeTopic, true
	}
	switch scope {
	case "", ScopeAbout:
		return ScopeAbout, true
	case ScopeTopic:
		return ScopeTopic, true
	}
	return "", false
}

// aboutYou tells a note that comes with the profile: a preference or fact
// not kept by topic. Notes from before scopes have none, and stay there.
func aboutYou(e db.MemoryEntry) bool {
	return (e.Kind == Preference || e.Kind == Fact) && e.Scope != ScopeTopic
}

// States.
const (
	Active     = "active"
	Proposed   = "proposed"
	Superseded = "superseded"
	Expired    = "expired"
	Deleted    = "deleted"
)

const (
	// maxText bounds a note: one sentence.
	maxText = 200
	// activityLife is how long an activity stays, unless the user edited it.
	activityLife = 30 * 24 * time.Hour
	// datedLife is how long a note that will date stays, such as a current
	// version or a team's size.
	datedLife = 90 * 24 * time.Hour
	// keep is how long a deleted or replaced note stays, for Undo.
	keep = 30 * 24 * time.Hour
)

// now is the clock; tests replace it.
var now = time.Now

func validKind(k string) bool {
	switch k {
	case Preference, Fact, Decision, Activity:
		return true
	}
	return false
}

// Available reports whether the administrator left memory on (KWA_MEMORY,
// on by default).
func Available() bool {
	switch strings.ToLower(strings.TrimSpace(env.Get("KWA_MEMORY"))) {
	case "0", "false", "no", "off":
		return false
	}
	return true
}

// onKey keeps the user's own switch, Let KWA remember things.
const onKey = "memory_on"

// On reports whether KWA adds and uses notes: available, and the user's
// switch on (the default). Off, it does neither; the notes stay.
func On() bool {
	if !Available() {
		return false
	}
	v, ok := db.GetAppMeta(onKey)
	return !ok || v != "off"
}

// onChange runs when the user's switch changes; Setup sets it.
var onChange = func() {}

// SetOn sets the user's switch.
func SetOn(on bool) error {
	v := "on"
	if !on {
		v = "off"
	}
	// What was said while memory was off stays unread.
	if on && !On() {
		if err := db.MarkMemoryRead(); err != nil {
			return err
		}
	}
	if err := db.SetAppMeta(onKey, v); err != nil {
		return err
	}
	onChange()
	return nil
}

// ErrSecret refuses a note that looks like a password or a key.
var ErrSecret = errors.New("that looks like a password or key, so it wasn't kept")

// looksSecret tells a note that the diagnostics' redaction would change.
func looksSecret(s string) bool { return diagnostics.Redact(s) != s }

// ErrNotFound is a note that doesn't exist.
var ErrNotFound = errors.New("no such note")

// Ref is how the agent names a note: m and its ID.
func Ref(id int64) string { return "m" + strconv.FormatInt(id, 10) }

// parseRef reads m12 or 12.
func parseRef(s string) (int64, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(strings.ToLower(s)), "m")
	id, err := strconv.ParseInt(s, 10, 64)
	return id, err == nil && id > 0
}

// cleanText checks a note's text: one line, not empty, not too long, no
// secrets.
func cleanText(s string) (string, error) {
	t := strings.Join(strings.Fields(s), " ")
	if t == "" {
		return "", errors.New("a note needs text")
	}
	if len([]rune(t)) > maxText {
		return "", fmt.Errorf("keep a note to one sentence, at most %d characters", maxText)
	}
	if looksSecret(t) {
		return "", ErrSecret
	}
	return t, nil
}

// expiry is when a note expires: an activity after activityLife, a note that
// will date after datedLife, any other never.
func expiry(kind string, dated bool, at time.Time) string {
	switch {
	case kind == Activity:
		return at.Add(activityLife).UTC().Format(time.RFC3339)
	case dated:
		return at.Add(datedLife).UTC().Format(time.RFC3339)
	}
	return ""
}

// RememberRequest is a note the user asked the agent to keep.
type RememberRequest struct {
	Text string `json:"text"`
	Kind string `json:"kind"`
	// Triggers are words that make it relevant later; without them, the
	// text's own.
	Triggers string `json:"triggers"`
	// Scope is about (the default) or topic, for a preference or fact.
	Scope string `json:"scope"`
	// Internal marks what shouldn't leave the company.
	Internal bool `json:"internal"`
	// Replaces names a note this one replaces, such as one it contradicts.
	Replaces string `json:"replaces"`
	// Dir is the folder of the recall server that sent it, which names the
	// chat.
	Dir string `json:"dir"`
}

// Remember keeps a note the user asked for, and tells the chat.
func Remember(req RememberRequest) (db.MemoryEntry, error) {
	if !On() {
		return db.MemoryEntry{}, errors.New("memory is off, so nothing was kept")
	}
	text, err := cleanText(req.Text)
	if err != nil {
		return db.MemoryEntry{}, err
	}
	kind := strings.ToLower(strings.TrimSpace(req.Kind))
	if kind == "" {
		kind = Fact
	}
	if !validKind(kind) {
		return db.MemoryEntry{}, fmt.Errorf("kind %q isn't preference, fact, decision or activity", req.Kind)
	}
	scope, ok := scopeFor(kind, req.Scope)
	if !ok {
		return db.MemoryEntry{}, fmt.Errorf("scope %q isn't about or topic", req.Scope)
	}
	if looksSecret(req.Triggers) {
		return db.MemoryEntry{}, ErrSecret
	}
	at := now()
	e := db.MemoryEntry{
		Kind:       kind,
		Text:       text,
		Triggers:   triggersFrom(req.Triggers, text),
		Importance: 8,
		Origin:     OriginAsked,
		State:      Active,
		ExpiresAt:  expiry(kind, false, at),
		Scope:      scope,
		Internal:   req.Internal,
	}
	if req.Dir != "" {
		e.SessionID, e.TurnID = chat.TurnIn(req.Dir)
		if e.SessionID != "" {
			e.ChatTitle, e.ProjectID = db.SessionTitleAndProject(e.SessionID)
		}
	}
	// The same note again is the note already kept.
	for _, x := range db.ListMemory(Active) {
		if fold(x.Text) == fold(text) {
			return x, nil
		}
	}
	id, err := db.CreateMemory(e)
	if err != nil {
		return db.MemoryEntry{}, err
	}
	e.ID = id
	if old, ok := parseRef(req.Replaces); ok {
		if x := db.GetMemory(old); x != nil && x.State == Active && x.ID != id {
			x.State, x.SupersededBy = Superseded, id
			db.UpdateMemory(*x)
		}
	}
	saved := db.GetMemory(id)
	if saved != nil {
		e = *saved
	}
	if e.SessionID != "" {
		chat.AppendToTurn(e.SessionID, map[string]any{"type": "memory_changed", "action": "remembered", "note": e, "turn_id": e.TurnID})
	}
	return e, nil
}

// Forget deletes a note the user asked the agent to forget, kept a while for
// Undo, and tells the chat it was asked in.
func Forget(ref, dir string) (db.MemoryEntry, error) {
	id, ok := parseRef(ref)
	if !ok {
		return db.MemoryEntry{}, ErrNotFound
	}
	e, err := Delete(id)
	if err != nil {
		return e, err
	}
	if dir != "" {
		if sid, turn := chat.TurnIn(dir); sid != "" {
			chat.AppendToTurn(sid, map[string]any{"type": "memory_changed", "action": "forgot", "note": e, "turn_id": turn})
		}
	}
	return e, nil
}

// Add keeps a note the user wrote, about them.
func Add(kind, text string) (db.MemoryEntry, error) { return AddNote(kind, "", text, "", false) }

// AddNote keeps a note the user wrote, about them or by topic, and internal
// or not. A note by topic without triggers comes up with the words of its
// text.
func AddNote(kind, scope, text, triggers string, internal bool) (db.MemoryEntry, error) {
	if !validKind(kind) {
		return db.MemoryEntry{}, fmt.Errorf("kind %q isn't preference, fact, decision or activity", kind)
	}
	sc, ok := scopeFor(kind, scope)
	if !ok {
		return db.MemoryEntry{}, fmt.Errorf("scope %q isn't about or topic", scope)
	}
	t, err := cleanText(text)
	if err != nil {
		return db.MemoryEntry{}, err
	}
	if looksSecret(triggers) {
		return db.MemoryEntry{}, ErrSecret
	}
	e := db.MemoryEntry{Kind: kind, Text: t, Triggers: triggersFrom(triggers, t), Importance: 8, Origin: OriginUser, State: Active, Scope: sc, Internal: internal}
	id, err := db.CreateMemory(e)
	if err != nil {
		return db.MemoryEntry{}, err
	}
	return *db.GetMemory(id), nil
}

// NoteChange is what an edit changes; nil leaves it as it is.
type NoteChange struct {
	Kind     *string `json:"kind"`
	Scope    *string `json:"scope"`
	Text     *string `json:"text"`
	Triggers *string `json:"triggers"`
	Internal *bool   `json:"internal"`
}

// Edit changes a note. An edited note is the user's: nothing changes it
// without asking, and it doesn't expire.
func Edit(id int64, c NoteChange) (db.MemoryEntry, error) {
	e := db.GetMemory(id)
	if e == nil || e.State == Deleted {
		return db.MemoryEntry{}, ErrNotFound
	}
	if c.Kind != nil {
		if !validKind(*c.Kind) {
			return db.MemoryEntry{}, fmt.Errorf("kind %q isn't preference, fact, decision or activity", *c.Kind)
		}
		e.Kind = *c.Kind
	}
	scope := e.Scope
	if c.Scope != nil {
		scope = *c.Scope
	}
	sc, ok := scopeFor(e.Kind, scope)
	if !ok {
		return db.MemoryEntry{}, fmt.Errorf("scope %q isn't about or topic", scope)
	}
	e.Scope = sc
	if c.Text != nil {
		t, err := cleanText(*c.Text)
		if err != nil {
			return db.MemoryEntry{}, err
		}
		if t != e.Text {
			e.Text, e.Triggers = t, triggersFrom("", t)
		}
	}
	if c.Triggers != nil {
		if looksSecret(*c.Triggers) {
			return db.MemoryEntry{}, ErrSecret
		}
		e.Triggers = triggersFrom(*c.Triggers, e.Text)
	}
	if c.Internal != nil {
		e.Internal = *c.Internal
	}
	e.Origin, e.ExpiresAt = OriginUser, ""
	if e.State == Expired {
		e.State = Active
	}
	if err := db.UpdateMemory(*e); err != nil {
		return db.MemoryEntry{}, err
	}
	return *db.GetMemory(id), nil
}

// Delete deletes a note, kept a while for Undo.
func Delete(id int64) (db.MemoryEntry, error) {
	e := db.GetMemory(id)
	if e == nil || e.State == Deleted {
		return db.MemoryEntry{}, ErrNotFound
	}
	e.State = Deleted
	if err := db.UpdateMemory(*e); err != nil {
		return db.MemoryEntry{}, err
	}
	return *e, nil
}

// Restore brings back a deleted note.
func Restore(id int64) (db.MemoryEntry, error) {
	e := db.GetMemory(id)
	if e == nil || e.State != Deleted {
		return db.MemoryEntry{}, ErrNotFound
	}
	e.State = Active
	if err := db.UpdateMemory(*e); err != nil {
		return db.MemoryEntry{}, err
	}
	return *e, nil
}

// Notes returns the notes the user sees: active and proposed.
func Notes() []db.MemoryEntry { return db.ListMemory(Active, Proposed) }

// Search ranks the active notes by how many of the query's words they
// match, in their text or triggers, then by the chat's project, importance
// and recency.
func Search(query, projectID string, limit int) []db.MemoryEntry {
	q := words(query)
	if len(q) == 0 {
		return []db.MemoryEntry{}
	}
	type scored struct {
		e db.MemoryEntry
		n int
	}
	list := []scored{}
	for _, e := range db.ListMemory(Active) {
		in := words(e.Text + " " + e.Triggers)
		if n := hits(q, in); n > 0 {
			list = append(list, scored{e, n})
		}
	}
	sort.SliceStable(list, func(i, j int) bool { return better(list[i].e, list[j].e, list[i].n, list[j].n, projectID) })
	out := []db.MemoryEntry{}
	for i := 0; i < len(list) && i < limit; i++ {
		out = append(out, list[i].e)
	}
	return out
}

// better orders notes: more matches, the chat's project, importance, newer.
func better(a, b db.MemoryEntry, na, nb int, projectID string) bool {
	if na != nb {
		return na > nb
	}
	if projectID != "" && (a.ProjectID == projectID) != (b.ProjectID == projectID) {
		return a.ProjectID == projectID
	}
	if a.Importance != b.Importance {
		return a.Importance > b.Importance
	}
	return a.ID > b.ID
}

// ForgetAll deletes every note, past Undo.
func ForgetAll() error {
	if err := db.DeleteAllMemory(); err != nil {
		return err
	}
	// A clean slate: learning from past chats can run again.
	return db.SetAppMeta(learnedKey, "")
}

// Export writes every note as Markdown.
func Export() string {
	var b strings.Builder
	b.WriteString("# My memory\n\nNotes Knowledge Worker Agent kept about me, " + now().Format("2 January 2006") + ".\n")
	sections := []struct{ title, kind string }{
		{"Preferences", Preference}, {"Facts", Fact}, {"Decisions", Decision}, {"Activities", Activity},
	}
	if line := microsoftLine(); line != "" {
		p, _ := storedMicrosoftProfile()
		b.WriteString("\n## From my Microsoft profile\n\n")
		for _, f := range [][2]string{{"Job title", p.Title}, {"Department", p.Department}, {"Manager", p.Manager}} {
			if f[1] != "" {
				b.WriteString("- " + f[0] + ": " + f[1] + "\n")
			}
		}
	}
	notes := db.ListMemory(Active, Proposed)
	for _, s := range sections {
		first := true
		for _, e := range notes {
			if e.Kind != s.kind {
				continue
			}
			if first {
				b.WriteString("\n## " + s.title + "\n\n")
				first = false
			}
			b.WriteString("- " + e.Text + " (" + describe(e) + ")\n")
		}
	}
	return b.String()
}

// describe says where a note came from and when, when a note by topic comes
// up, and whether it waits for the user.
func describe(e db.MemoryEntry) string {
	from := "you added it"
	switch {
	case e.Origin == OriginAsked:
		from = "you asked"
	case e.Origin == OriginAgent:
		from = "learned"
	case e.SessionID != "" || e.ChatTitle != "":
		from = "you confirmed it"
	}
	if e.ChatTitle != "" {
		from += " in " + e.ChatTitle
	}
	if t, err := time.Parse(time.RFC3339, e.CreatedAt); err == nil {
		from += ", " + t.Format("2 Jan 2006")
	}
	if !aboutYou(e) && e.Triggers != "" {
		from += "; comes up with " + e.Triggers
	}
	if e.Internal {
		from += "; internal"
	}
	if t, err := time.Parse(time.RFC3339, e.ExpiresAt); err == nil {
		from += "; until " + t.Format("2 Jan 2006")
	}
	if e.State == Proposed {
		from += "; waiting for you to accept it"
	}
	return from
}

// Accept makes a proposal a note of the user's, in place of the note it
// would replace.
func Accept(id int64) (db.MemoryEntry, error) {
	e := db.GetMemory(id)
	if e == nil || e.State != Proposed {
		return db.MemoryEntry{}, ErrNotFound
	}
	if old := db.GetMemory(e.Replaces); old != nil && old.State == Active {
		old.State, old.SupersededBy = Superseded, e.ID
		db.UpdateMemory(*old)
	}
	e.State, e.Origin, e.ExpiresAt = Active, OriginUser, ""
	if err := db.UpdateMemory(*e); err != nil {
		return db.MemoryEntry{}, err
	}
	return *e, nil
}

// Dismiss drops a proposal.
func Dismiss(id int64) (db.MemoryEntry, error) {
	e := db.GetMemory(id)
	if e == nil || e.State != Proposed {
		return db.MemoryEntry{}, ErrNotFound
	}
	e.State = Deleted
	if err := db.UpdateMemory(*e); err != nil {
		return db.MemoryEntry{}, err
	}
	return *e, nil
}

// Change is a change memory made on its own, with the notes it touched.
type Change struct {
	db.MemoryChange
	Note     *db.MemoryEntry `json:"note,omitempty"`
	Replaced *db.MemoryEntry `json:"replaced,omitempty"`
	// Count is how many notes a batch, such as learning from past chats,
	// still keeps; its action is then "learned".
	Count int `json:"count,omitempty"`
}

// History returns the changes memory made on its own in the last 30 days
// that Undo can still take back: those whose note is still kept.
func History() []Change {
	out := []Change{}
	batches := map[string]int{}
	for _, c := range db.ListMemoryChanges(now().Add(-keep)) {
		if c.Batch != "" {
			// One entry for the batch, where its newest change is.
			i, seen := batches[c.Batch]
			if !seen {
				i = len(out)
				batches[c.Batch] = i
				out = append(out, Change{MemoryChange: c})
				out[i].Action = "learned"
			}
			if e := db.GetMemory(c.EntryID); e != nil && (e.State == Active || e.State == Proposed) && !c.Undone {
				out[i].Count++
			}
			continue
		}
		x := Change{MemoryChange: c, Note: db.GetMemory(c.EntryID)}
		if x.Note == nil || x.Note.State != Active {
			continue
		}
		if c.ReplacedID != 0 {
			x.Replaced = db.GetMemory(c.ReplacedID)
		}
		out = append(out, x)
	}
	kept := out[:0]
	for _, x := range out {
		if x.Batch == "" || x.Count > 0 {
			kept = append(kept, x)
		}
	}
	return kept
}

// Undo takes back a change memory made on its own: an added note goes, a
// replaced one comes back. A change in a batch takes the whole batch back,
// and learning from past chats can then run again.
func Undo(changeID int64) error {
	c := db.GetMemoryChange(changeID)
	if c == nil || c.Undone {
		return ErrNotFound
	}
	if c.Batch == "" {
		return undoOne(*c)
	}
	for _, x := range db.ListMemoryBatch(c.Batch) {
		if !x.Undone {
			if err := undoOne(x); err != nil {
				return err
			}
		}
	}
	if l, ok := learnedRecord(); ok && l.Batch == c.Batch {
		db.SetAppMeta(learnedKey, "")
		endLearning("", "", 0)
	}
	return nil
}

func undoOne(c db.MemoryChange) error {
	// A note proposed in a batch goes only while it waits: once accepted,
	// it's the user's.
	if e := db.GetMemory(c.EntryID); e != nil && e.State != Deleted && (c.Action != "proposed" || e.State == Proposed) {
		e.State = Deleted
		db.UpdateMemory(*e)
	}
	if c.ReplacedID != 0 {
		if old := db.GetMemory(c.ReplacedID); old != nil && old.State == Superseded {
			old.State, old.SupersededBy = Active, 0
			db.UpdateMemory(*old)
		}
	}
	return db.SetMemoryChangeUndone(c.ID)
}

// LearnedIn counts the notes kept in the background in a chat, which
// deleting it can forget too.
func LearnedIn(sessionID string) int {
	n := 0
	for _, e := range db.ListChatMemory(sessionID) {
		if e.Origin == OriginAgent && (e.State == Active || e.State == Proposed) {
			n++
		}
	}
	return n
}

// ForgetChat forgets the notes kept in the background in a chat, as the chat
// is deleted. Notes the user asked for or wrote stay.
func ForgetChat(sessionID string) {
	for _, e := range db.ListChatMemory(sessionID) {
		if e.Origin == OriginAgent && (e.State == Active || e.State == Proposed) {
			e.State = Deleted
			db.UpdateMemory(e)
		}
	}
}

// Purge expires old activities, and removes deleted and replaced notes and
// old history after keeping them for Undo.
func Purge() {
	db.PurgeMemory(now().Add(-keep), now())
	db.PurgeMemoryHistory(now().Add(-keep))
}

// Start purges at start and every hour, reads idle chats, and keeps the
// user's Microsoft profile current.
func Start() {
	startReading()
	startMicrosoftProfile()
	go func() {
		Purge()
		t := time.NewTicker(time.Hour)
		defer t.Stop()
		for range t.C {
			Purge()
		}
	}()
}
