// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package memory

import (
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/chat"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/config"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/db"
)

// said adds a message written daysAgo, with no record of its turn's tools:
// what chats from before memory read them look like.
func said(t *testing.T, sid, role, text, guest string, daysAgo int) {
	t.Helper()
	turn := fmt.Sprintf("%s-%d-%d", sid, daysAgo, len(text))
	var err error
	if role == "user" {
		err = db.AddUserMessage(sid, text, guest, "Sam", turn)
	} else {
		err = db.AddTurnMessage(sid, role, text, "", turn)
	}
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().Add(-time.Duration(daysAgo) * 24 * time.Hour).UTC().Format("2006-01-02 15:04:05")
	db.DB.Exec(`UPDATE messages SET created_at = ? WHERE id = (SELECT MAX(id) FROM messages)`, at)
}

// fakeModel answers each call with changes made by make, and records what it
// was given.
func fakeModel(t *testing.T, make func(call int, input string) string) *[]string {
	t.Helper()
	var mu sync.Mutex
	var inputs []string
	smallModel = func() string { return "fake/small" }
	runModel = func(model, input string) (string, error) {
		mu.Lock()
		inputs = append(inputs, input)
		n := len(inputs)
		mu.Unlock()
		return make(n, input), nil
	}
	t.Cleanup(func() { smallModel, runModel = config.SmallModel, runExtraction })
	return &inputs
}

func waitLearning(t *testing.T) LearnStatus {
	t.Helper()
	for i := 0; i < 200; i++ {
		if st := Learning(); st.State != "running" {
			return st
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("still learning")
	return LearnStatus{}
}

func resetLearning(t *testing.T) {
	t.Cleanup(func() { endLearning("", "", 0) })
}

// It reads the owner's messages of the last 30 days that memory never read,
// oldest chat first and a long chat in pieces; keeps preferences, facts and
// decisions dated by their chat; and Undo takes it all back.
func TestLearnFromPastChats(t *testing.T) {
	setup(t)
	resetLearning(t)
	cfg := config.DefaultSessionConfig()
	for _, id := range []string{"a", "b", "old", "read", "tmp"} {
		db.CreateSession(id, cfg)
	}
	said(t, "a", "user", "I'm the product manager for Acme.", "", 20)
	said(t, "a", "assistant", "SECRET REPLY: noted.", "", 20)
	said(t, "a", "user", "Guests say: remember I like cats.", "guest-1", 19)
	said(t, "b", "user", "Write in US English from now on.", "", 5)
	said(t, "b", "user", strings.Repeat("pasted document ", 700), "", 4)
	said(t, "old", "user", "From forty days ago.", "", 40)
	turn(t, "read", "r1", "Already read by the background reader.", "OK.", "")
	tmp := cfg
	tmp.Temporary = true
	db.UpdateSessionConfig("tmp", tmp)
	said(t, "tmp", "user", "A temporary chat.", "", 3)
	// The first start marks everything so far read.
	db.MarkMemoryRead()
	// Since then, the background reader's.
	said(t, "a", "user", "Written after the start.", "", 0)

	inputs := fakeModel(t, func(call int, input string) string {
		return fmt.Sprintf(`{"changes":[{"op":"add","kind":"activity","text":"Did a thing %d.","triggers":"thing"},{"op":"add","kind":"fact","scope":"topic","text":"Note %d.","triggers":"note"}]}`, call, call)
	})
	if !Learning().Offered {
		t.Fatal("not offered")
	}
	if err := StartLearning(); err != nil {
		t.Fatal(err)
	}
	st := waitLearning(t)
	if st.State != "done" || st.Chats != 2 || st.Read != 2 || st.Notes != 3 || st.DoneAt == "" || st.Offered {
		t.Fatalf("status: %+v", st)
	}
	if len(*inputs) != 3 {
		t.Fatalf("calls: %d", len(*inputs))
	}
	all := strings.Join(*inputs, "\n")
	for _, never := range []string{"SECRET REPLY", "cats", "forty days", "Already read", "temporary chat", "after the start"} {
		if strings.Contains(all, never) {
			t.Errorf("read %q", never)
		}
	}
	if !strings.Contains((*inputs)[0], "product manager") || !strings.Contains((*inputs)[1], "US English") ||
		!strings.Contains((*inputs)[2], "pasted document") || strings.Contains((*inputs)[0], "activity: something") {
		t.Errorf("order or pieces:\n%s", all)
	}
	notes := db.ListMemory(Active)
	if len(notes) != 3 {
		t.Fatalf("notes: %+v", notes)
	}
	for _, e := range notes {
		if e.Kind != Fact || e.Origin != OriginAgent {
			t.Errorf("note: %+v", e)
		}
		created, _ := time.Parse(time.RFC3339, e.CreatedAt)
		if e.SessionID == "a" && time.Since(created) < 19*24*time.Hour {
			t.Errorf("not dated by its chat: %s", e.CreatedAt)
		}
	}
	if err := StartLearning(); err == nil {
		t.Error("learned twice")
	}

	h := History()
	if len(h) != 1 || h[0].Action != "learned" || h[0].Count != 3 {
		t.Fatalf("history: %+v", h)
	}
	if err := Undo(h[0].ID); err != nil {
		t.Fatal(err)
	}
	if left := db.ListMemory(Active); len(left) != 0 || len(History()) != 0 || !Learning().Offered {
		t.Errorf("after Undo: %d notes, %+v", len(left), History())
	}

	// Forget everything also lets it run again.
	StartLearning()
	waitLearning(t)
	if Learning().Offered {
		t.Fatal("offered right after it ran")
	}
	ForgetAll()
	if !Learning().Offered {
		t.Error("not offered after Forget everything")
	}
}

// Notes about the user wait for the user. Undo takes back those still
// waiting, not one the user accepted. The prompt lists the user's skills, so
// a skill's own content isn't kept as a note.
func TestLearnProposesAboutTheUser(t *testing.T) {
	setup(t)
	resetLearning(t)
	db.CreateSession("a", config.DefaultSessionConfig())
	said(t, "a", "user", "I'm the product manager for Acme, and I prefer short answers.", "", 10)
	db.MarkMemoryRead()
	listSkills = func(string) []chat.SkillSummary {
		return []chat.SkillSummary{{Name: "rfe-to-prd", Description: "Turns an RFE into a PRD."}}
	}
	inputs := fakeModel(t, func(int, string) string {
		return `{"changes":[{"op":"add","kind":"fact","scope":"about","text":"Product manager for Acme."},` +
			`{"op":"add","kind":"preference","scope":"about","text":"Prefers short answers."}]}`
	})
	if err := StartLearning(); err != nil {
		t.Fatal(err)
	}
	if st := waitLearning(t); st.State != "done" || st.Notes != 2 {
		t.Fatalf("status: %+v", st)
	}
	if !strings.Contains((*inputs)[0], "rfe-to-prd: Turns an RFE into a PRD.") {
		t.Errorf("no skills in the prompt:\n%s", (*inputs)[0])
	}
	waiting := db.ListMemory(Proposed)
	if len(waiting) != 2 || len(db.ListMemory(Active)) != 0 {
		t.Fatalf("waiting: %+v", waiting)
	}
	if _, err := Accept(find(t, "Product manager for Acme.").ID); err != nil {
		t.Fatal(err)
	}
	h := History()
	if len(h) != 1 || h[0].Count != 2 {
		t.Fatalf("history: %+v", h)
	}
	if err := Undo(h[0].ID); err != nil {
		t.Fatal(err)
	}
	if find(t, "Product manager for Acme.").State != Active || find(t, "Prefers short answers.").State != Deleted {
		t.Error("Undo after one was accepted")
	}
}

// Once the chats are read, one more call reads the names of the chats of the
// last 30 days and proposes the user's recurring responsibilities: new
// notes about the user only, which wait for the user and Undo takes back.
func TestLearnProposesResponsibilities(t *testing.T) {
	setup(t)
	resetLearning(t)
	named := func(id, label string, temporary bool, daysAgo int) {
		cfg := config.DefaultSessionConfig()
		cfg.Label, cfg.Temporary = label, temporary
		db.CreateSession(id, cfg)
		said(t, id, "user", "Work on "+label, "", daysAgo)
	}
	named("r1", "Market report October", false, 20)
	named("r2", "Market report November", false, 2)
	named("r3", "Fix the login page", false, 3)
	named("tmp", "Secret temporary plan", true, 3)
	named("old", "Market report August", false, 45)
	db.CreateSession("unnamed", config.DefaultSessionConfig())
	said(t, "unnamed", "user", "Hello", "", 1)
	db.MarkMemoryRead()
	inputs := fakeModel(t, func(_ int, input string) string {
		if !strings.Contains(input, "--- CHATS ---") {
			return `{"changes":[]}`
		}
		return `{"changes":[{"op":"add","kind":"preference","scope":"topic","text":"The user writes the monthly market report.","internal":true},` +
			`{"op":"replace","id":"m1","kind":"fact","text":"Replaced."},` +
			`{"op":"add","kind":"fact","text":"The user owns the login page."}]}`
	})
	if err := StartLearning(); err != nil {
		t.Fatal(err)
	}
	if st := waitLearning(t); st.State != "done" || st.Notes != 2 {
		t.Fatalf("status: %+v", st)
	}
	last := (*inputs)[len(*inputs)-1]
	for _, want := range []string{"- Market report November\n- Fix the login page\n- Market report October\n"} {
		if !strings.Contains(last, want) {
			t.Errorf("chats listed:\n%s", last)
		}
	}
	for _, never := range []string{"Secret temporary", "August", "New chat"} {
		if strings.Contains(last, never) {
			t.Errorf("lists %q", never)
		}
	}
	report := find(t, "The user writes the monthly market report.")
	if report.State != Proposed || report.Kind != Fact || report.Scope != ScopeAbout || report.Internal || report.ChatTitle != responsibilitiesFrom {
		t.Errorf("a recurring responsibility: %+v", report)
	}
	h := History()
	if len(h) != 1 || h[0].Count != 2 {
		t.Fatalf("history: %+v", h)
	}
	Undo(h[0].ID)
	if len(db.ListMemory(Proposed)) != 0 {
		t.Error("Undo left proposals")
	}
}

// A long chat keeps at most 3 notes, and its other pieces aren't read.
func TestLearnCapsAChat(t *testing.T) {
	setup(t)
	resetLearning(t)
	db.CreateSession("long", config.DefaultSessionConfig())
	for i := 0; i < 4; i++ {
		said(t, "long", "user", strings.Repeat(fmt.Sprintf("part %d ", i), 1200), "", 10-i)
	}
	db.MarkMemoryRead()
	inputs := fakeModel(t, func(call int, _ string) string {
		return fmt.Sprintf(`{"changes":[{"op":"add","kind":"decision","text":"Decision %d.a","triggers":"plan"},{"op":"add","kind":"decision","text":"Decision %d.b","triggers":"plan"}]}`, call, call)
	})
	if err := StartLearning(); err != nil {
		t.Fatal(err)
	}
	if st := waitLearning(t); st.Notes != 3 || len(*inputs) != 2 {
		t.Errorf("a long chat: %d notes in %d calls", st.Notes, len(*inputs))
	}
}

// It keeps at most 30 notes, and stops when the model doesn't answer.
func TestLearningLimits(t *testing.T) {
	setup(t)
	resetLearning(t)
	for i := 0; i < 16; i++ {
		sid := fmt.Sprintf("c%d", i)
		db.CreateSession(sid, config.DefaultSessionConfig())
		said(t, sid, "user", "Something about "+sid, "", 20-i)
	}
	db.MarkMemoryRead()
	fakeModel(t, func(call int, input string) string {
		var cs []string
		for j := 0; j < 5; j++ {
			cs = append(cs, fmt.Sprintf(`{"op":"add","kind":"decision","text":"Decision %d.%d.","triggers":"plan"}`, call, j))
		}
		return `{"changes":[` + strings.Join(cs, ",") + `]}`
	})
	StartLearning()
	if st := waitLearning(t); st.Notes != learnMaxNotes || len(db.ListMemory(Active)) != learnMaxNotes {
		t.Errorf("cap: %+v", st)
	}

	setup(t)
	db.CreateSession("x", config.DefaultSessionConfig())
	for i := 0; i < 4; i++ {
		db.CreateSession(fmt.Sprintf("y%d", i), config.DefaultSessionConfig())
		said(t, fmt.Sprintf("y%d", i), "user", "Hello", "", 3)
	}
	db.MarkMemoryRead()
	smallModel = func() string { return "fake/small" }
	calls := 0
	runModel = func(string, string) (string, error) { calls++; return "", errors.New("model down") }
	if err := StartLearning(); err != nil {
		t.Fatal(err)
	}
	if st := waitLearning(t); st.State != "failed" || !strings.Contains(st.Error, "model down") || calls != learnFailures || !st.Offered {
		t.Errorf("failure: %+v after %d calls", st, calls)
	}
}

func TestChunks(t *testing.T) {
	ps := []part{{"a", "t1"}, {strings.Repeat("b", maxTranscript-10), "t2"}, {strings.Repeat("c", maxTranscript+50), "t3"}, {"d", "t4"}}
	cs := chunks(ps)
	if len(cs) != 3 || cs[0].at != "t2" || cs[1].at != "t3" || cs[2].at != "t4" {
		t.Fatalf("chunks: %d", len(cs))
	}
	for _, c := range cs {
		if len(c.text) > maxTranscript {
			t.Errorf("piece of %d", len(c.text))
		}
	}
}
