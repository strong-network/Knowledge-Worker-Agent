// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package memory

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/chat"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/config"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/db"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/opencodev2"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/reminders"
)

func TestMain(m *testing.M) {
	home, _ := os.MkdirTemp("", "memory-home-")
	os.Setenv("HOME", home)
	os.Setenv("KWA_HOME", filepath.Join(home, "Knowledge_Worker_Agent"))
	os.Setenv("KWA_DB_BACKUP", "off")
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}

func setup(t *testing.T) {
	t.Helper()
	if err := db.Init(filepath.Join(t.TempDir(), "kwa.db")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	reminders.RecallOn = func() bool { return true }
	latestCompaction = func(context.Context, string) (string, error) { return "", nil }
	listSkills = func(string) []chat.SkillSummary { return nil }
	forgetCommon()
}

// Plurals, other forms and German compounds match; a phrase matches its
// words in a row; a short word doesn't match inside another.
func TestMatching(t *testing.T) {
	cases := []struct {
		trigger, message string
		want             bool
	}{
		{"presentation", "Can you finish the presentations?", true},
		{"Rechnung", "Wo sind die Rechnungen vom März?", true},
		{"Präsentation", "Die Quartalspräsentation ist fertig", true},
		{"deck", "Update the slide deck", true},
		{"CRM", "What's new in CRM?", true},
		{"policy", "Which policies apply?", true},
		{"migrate", "Plan the ticket migration", true},
		{"use case", "Add a use case for the demo", true},
		{"release notes", "Draft the release note", true},
		{"text to speech", "Use text-to-speech for it", true},
		{"N-1", "Is N-1 enough?", true},
		{"deck", "The decision is made", false},
		{"budget", "Plan the offsite", false},
		{"work", "Open the workspace", false},
		{"case", "Showcase it", false},
		{"agent", "Agentic work", false},
		{"use case", "Use the case study", false},
	}
	for _, c := range cases {
		if got := score(triggerTerms(c.trigger), tokens(c.message), nil) >= 2; got != c.want {
			t.Errorf("%q in %q: %v", c.trigger, c.message, got)
		}
	}
	if got := triggersFrom("", "Chose Postgres over MongoDB for the Acme ledger"); !strings.Contains(got, "postgres") || strings.Contains(got, "over") {
		t.Errorf("derived triggers: %q", got)
	}
	if got := triggersFrom("Use Case, release  notes, use case, the, x, CVE, N-1, ToC, TTS", ""); got != "use case, release notes, cve, n-1, toc" {
		t.Errorf("given triggers: %q", got)
	}
}

// A trigger the owner writes in more than 1 in 10 messages counts half: it
// brings a note in only with another trigger.
func TestCommonTriggers(t *testing.T) {
	setup(t)
	db.CreateSession("c1", config.DefaultSessionConfig())
	// "agent" in 1 in 4 messages, "battlecard" in 1 in 10.
	for i := 0; i < 40; i++ {
		msg := fmt.Sprintf("Item %d", i)
		switch {
		case i%4 == 0:
			msg = fmt.Sprintf("Ask the agent about item %d", i)
		case i%10 == 5:
			msg = "A battlecard for this item"
		}
		db.AddUserMessage("c1", msg, "", "", fmt.Sprintf("t%d", i))
	}
	db.AddUserMessage("c1", "A guest says battlecard battlecard", "g1", "Sam", "tg")
	note := triggerTerms("agent, battlecard, competitor")
	for msg, want := range map[string]bool{
		"Ask the agent":                false,
		"Update the battlecard":        true,
		"The agent beats a competitor": true,
		"Competitor and battlecard":    true,
	} {
		if got := score(note, tokens(msg), isCommon) >= 2; got != want {
			t.Errorf("%q: %v", msg, got)
		}
	}
	if !isCommon([]string{"agent"}) || isCommon([]string{"battlecard"}) {
		t.Error("common words")
	}
	Remember(RememberRequest{Text: "Battlecards cite a source for each claim.", Kind: "decision", Triggers: "agent, battlecard"})
	if text, _ := matching("Ask the agent", "", map[string]bool{}); text != "" {
		t.Errorf("a common word alone:\n%s", text)
	}
	if text, _ := matching("A new battlecard", "", map[string]bool{}); !strings.Contains(text, "Battlecards cite") {
		t.Errorf("a distinctive word:\n%s", text)
	}
}

// A note the user asks for is kept once, a secret isn't, a correction
// replaces the note it names, and an activity expires.
func TestRemember(t *testing.T) {
	setup(t)
	pref, err := Remember(RememberRequest{Text: "Prefers short answers.", Kind: "preference"})
	if err != nil || pref.Origin != OriginAsked || pref.State != Active || pref.Triggers == "" {
		t.Fatalf("remember: %+v, %v", pref, err)
	}
	if again, _ := Remember(RememberRequest{Text: "prefers SHORT answers.", Kind: "preference"}); again.ID != pref.ID {
		t.Errorf("the same note twice: %d and %d", pref.ID, again.ID)
	}
	if _, err := Remember(RememberRequest{Text: "My token is ghp_abcdefghijklmnopqrstuvwxyz0123456789", Kind: "fact"}); err != ErrSecret {
		t.Errorf("a secret: %v", err)
	}
	if _, err := Remember(RememberRequest{Text: strings.Repeat("long ", 50), Kind: "fact"}); err == nil {
		t.Error("a long note was kept")
	}
	long, _ := Remember(RememberRequest{Text: "Prefers detailed answers.", Kind: "preference", Replaces: Ref(pref.ID)})
	if old := db.GetMemory(pref.ID); old.State != Superseded || old.SupersededBy != long.ID {
		t.Errorf("replaced: %+v", old)
	}
	act, _ := Remember(RememberRequest{Text: "Shipped version 2.2.2.", Kind: "activity"})
	if act.ExpiresAt == "" {
		t.Error("an activity doesn't expire")
	}
	if e, _ := Edit(act.ID, NoteChange{}); e.ExpiresAt != "" || e.Origin != OriginUser {
		t.Errorf("an edited activity: %+v", e)
	}
	if found := Search("answers", "", 5); len(found) != 1 || found[0].ID != long.ID {
		t.Errorf("search: %+v", found)
	}
}

// The turn context, lane by lane.
func TestTurnContext(t *testing.T) {
	setup(t)
	db.CreateSession("c1", config.DefaultSessionConfig())
	cfg := config.DefaultSessionConfig()
	Add(Preference, "Write in US English.")
	Add(Fact, "Product manager for the Acme billing service.")
	Remember(RememberRequest{Text: "Chose Postgres over MongoDB for the Acme ledger.", Kind: "decision", Triggers: "MongoDB, Postgres, ledger"})
	AddNote(Preference, ScopeTopic, "Keep docs articles short.", "docs, article", false)

	first := TurnContext("c1", "", "Hello", cfg, false, false)
	for _, want := range []string{"[System — date and reminders]", "tools.recall.memory_remember", "Write in US English. (m1)", "Product manager"} {
		if !strings.Contains(first, want) {
			t.Errorf("first turn lacks %q:\n%s", want, first)
		}
	}
	if strings.Contains(first, "MongoDB") || strings.Contains(first, "docs articles") {
		t.Errorf("a note by topic came without a match:\n%s", first)
	}
	if second := TurnContext("c1", "ses_1", "How is the slide going?", cfg, false, false); second != "" {
		t.Errorf("second turn:\n%s", second)
	}
	match := TurnContext("c1", "ses_1", "Should we switch the ledger to MongoDB?", cfg, false, false)
	if !strings.Contains(match, "Chose Postgres over MongoDB") || strings.Contains(match, "US English") {
		t.Errorf("a matching message:\n%s", match)
	}
	if again := TurnContext("c1", "ses_1", "More about MongoDB", cfg, false, false); again != "" {
		t.Errorf("the same note twice:\n%s", again)
	}

	Add(Preference, "Use metric units.")
	if changed := TurnContext("c1", "ses_1", "ok", cfg, false, false); !strings.Contains(changed, "metric") || strings.Contains(changed, "date and reminders") {
		t.Errorf("after the profile changed:\n%s", changed)
	}
	for i := 0; i < profileEvery-1; i++ {
		if b := TurnContext("c1", "ses_1", "ok", cfg, false, false); b != "" {
			t.Fatalf("turn %d:\n%s", i, b)
		}
	}
	if b := TurnContext("c1", "ses_1", "ok", cfg, false, false); !strings.Contains(b, "US English") {
		t.Errorf("after %d turns, no profile:\n%s", profileEvery, b)
	}

	latestCompaction = func(context.Context, string) (string, error) { return "msg_9", nil }
	if b := TurnContext("c1", "ses_1", "MongoDB again", cfg, false, false); !strings.Contains(b, "date and reminders") || !strings.Contains(b, "US English") || !strings.Contains(b, "Chose Postgres") {
		t.Errorf("after a compaction:\n%s", b)
	}

	if b := TurnContext("c1", "ses_1", "MongoDB", cfg, true, true); b != "" {
		t.Errorf("a guest's turn:\n%s", b)
	}
	db.CreateSession("shared", cfg)
	shared := TurnContext("shared", "", "MongoDB", cfg, false, true)
	if !strings.Contains(shared, "US English") || strings.Contains(shared, "Product manager") || strings.Contains(shared, "Chose Postgres") || strings.Contains(shared, "date and reminders") {
		t.Errorf("an owner's turn in a shared chat:\n%s", shared)
	}
	if n := UsedCount("c1"); n != 4 {
		t.Errorf("c1 used %d notes", n)
	}
	db.CreateSession("c2", cfg)
	if b := TurnContext("c2", "", "Update the docs article", cfg, false, false); !strings.Contains(b, "Keep docs articles short.") {
		t.Errorf("a preference by topic, matched:\n%s", b)
	}

	SetOn(false)
	db.CreateSession("off", cfg)
	if b := TurnContext("off", "", "MongoDB", cfg, false, false); strings.Contains(b, "US English") || strings.Contains(b, "memory_remember") || !strings.Contains(b, "date and reminders") {
		t.Errorf("with memory off:\n%s", b)
	}
	if _, err := Remember(RememberRequest{Text: "Anything.", Kind: "fact"}); err == nil {
		t.Error("kept a note with memory off")
	}
}

// While memory is off, opencode's configuration hides its tools.
func TestToolsHiddenWhileOff(t *testing.T) {
	setup(t)
	orig, origChange := opencodev2.ConnectorRules, onChange
	t.Cleanup(func() { opencodev2.ConnectorRules, onChange = orig, origChange })
	opencodev2.ConnectorRules = func() (map[string]string, []map[string]any) {
		return map[string]string{"github_*": "deny"}, nil
	}
	Setup()
	reloaded := make(chan bool, 1)
	onChange = func() { reloaded <- true }

	perm, pol := opencodev2.ConnectorRules()
	if perm[memoryTools] != "" || perm["github_*"] != "deny" || len(pol) != 0 {
		t.Errorf("memory on: %v %v", perm, pol)
	}
	SetOn(false)
	select {
	case <-reloaded:
	case <-time.After(time.Second):
		t.Error("turning memory off didn't reload opencode")
	}
	perm, pol = opencodev2.ConnectorRules()
	if perm[memoryTools] != "deny" || perm["github_*"] != "deny" || len(pol) != 1 {
		t.Errorf("memory off: %v %v", perm, pol)
	}
}
