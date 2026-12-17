// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package chat

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/config"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/db"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/opencodev2"
)

// fakeSessions stands in for opencode's sessions and their own rules.
type fakeSessions struct {
	rules    map[string][]opencodev2.PermissionRule
	dirs     map[string]string
	requests []string
	fail     error
}

func useFakeSessions(t *testing.T) *fakeSessions {
	t.Helper()
	f := &fakeSessions{rules: map[string][]opencodev2.PermissionRule{}, dirs: map[string]string{}}
	appliedRules.Range(func(k, _ any) bool { appliedRules.Delete(k); return true })
	oldGet, oldSet, oldCreate, oldFork := sessionPermissions, setSessionPermissions, createSession, forkSession
	sessionPermissions = func(_ context.Context, id string) ([]opencodev2.PermissionRule, error) {
		f.requests = append(f.requests, "GET "+id)
		if f.fail != nil {
			return nil, f.fail
		}
		return f.rules[id], nil
	}
	setSessionPermissions = func(_ context.Context, id string, rules []opencodev2.PermissionRule) error {
		f.requests = append(f.requests, "PATCH "+id)
		if f.fail != nil {
			return f.fail
		}
		f.rules[id] = rules
		return nil
	}
	createSession = func(_ context.Context, dir string, rules []opencodev2.PermissionRule) (string, error) {
		f.requests = append(f.requests, "CREATE")
		if f.fail != nil {
			return "", f.fail
		}
		id := fmt.Sprintf("ses_new%d", len(f.rules))
		f.rules[id], f.dirs[id] = rules, dir
		return id, nil
	}
	forkSession = func(_ context.Context, id string) (string, error) {
		f.requests = append(f.requests, "FORK "+id)
		if f.fail != nil {
			return "", f.fail
		}
		fork := fmt.Sprintf("ses_fork%d", len(f.rules))
		f.rules[fork] = f.rules[id]
		return fork, nil
	}
	t.Cleanup(func() {
		sessionPermissions, setSessionPermissions, createSession, forkSession = oldGet, oldSet, oldCreate, oldFork
		appliedRules.Range(func(k, _ any) bool { appliedRules.Delete(k); return true })
	})
	return f
}

func (f *fakeSessions) take() string {
	r := strings.Join(f.requests, ", ")
	f.requests = nil
	return r
}

// A guest's turn gets none of the recall server's tools; the owner's can't
// look up past chats or notes.
var deny = []opencodev2.PermissionRule{{Action: "recall_*", Resource: "*", Effect: "deny"}}
var ownerDeny = []opencodev2.PermissionRule{
	{Action: "recall_recall_*", Resource: "*", Effect: "deny"},
	{Action: "recall_memory_search", Resource: "*", Effect: "deny"},
}

func sharedChatDB(t *testing.T, id string, shared bool) {
	t.Helper()
	if err := db.Init(filepath.Join(t.TempDir(), "test.db")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := db.CreateSession(id, config.SessionConfig{}); err != nil {
		t.Fatal(err)
	}
	if err := db.SetSessionShared(id, shared); err != nil {
		t.Fatal(err)
	}
}

// While a chat is shared its session denies the recall tools, its other rules
// kept; once it isn't, KWA's rule goes. An unchanged chat costs no request.
func TestSharedChatDeniesRecall(t *testing.T) {
	f := useFakeSessions(t)
	sharedChatDB(t, "c1", true)
	f.rules["ses_1"] = []opencodev2.PermissionRule{{Action: "edit", Resource: "*", Effect: "ask"}}

	got, fork, err := prepareSession("c1", "ses_1", false, "/w", false, false)
	if err != nil || got != "ses_1" || fork {
		t.Fatalf("prepareSession = %q, %v, %v", got, fork, err)
	}
	want := append([]opencodev2.PermissionRule{{Action: "edit", Resource: "*", Effect: "ask"}}, ownerDeny...)
	if !reflect.DeepEqual(f.rules["ses_1"], want) {
		t.Errorf("rules %v", f.rules["ses_1"])
	}
	f.take()
	prepareSession("c1", "ses_1", false, "/w", false, false)
	if r := f.take(); r != "" {
		t.Errorf("an unchanged shared chat asked opencode: %s", r)
	}

	db.SetSessionShared("c1", false)
	prepareSession("c1", "ses_1", false, "/w", false, false)
	if !reflect.DeepEqual(f.rules["ses_1"], want[:1]) {
		t.Errorf("rules after sharing stopped %v", f.rules["ses_1"])
	}
	f.take()
	prepareSession("c1", "ses_1", false, "/w", false, false)
	if r := f.take(); r != "" {
		t.Errorf("an unchanged chat asked opencode: %s", r)
	}
}

// A shared chat without a session of its own gets one with the rule before
// its first turn, created or forked from its parent's, since a session that
// opencode run creates or forks has only what it copies.
func TestSharedChatsFirstTurnGetsASessionWithTheRule(t *testing.T) {
	f := useFakeSessions(t)
	sharedChatDB(t, "c2", true)
	got, fork, err := prepareSession("c2", "", false, "/w/c2", false, false)
	if err != nil || fork || got == "" || !reflect.DeepEqual(f.rules[got], ownerDeny) || f.dirs[got] != "/w/c2" {
		t.Fatalf("new session %q (%v, %v): rules %v, dir %q", got, fork, err, f.rules[got], f.dirs[got])
	}
	if db.GetOpencodeSession("c2") != got {
		t.Errorf("the session wasn't kept for the chat")
	}

	f.rules["ses_parent"] = nil
	got, fork, err = prepareSession("c2", "ses_parent", true, "/w/c2", false, false)
	if err != nil || fork || got == "ses_parent" || !reflect.DeepEqual(f.rules[got], ownerDeny) {
		t.Fatalf("forked session %q (%v, %v): rules %v", got, fork, err, f.rules[got])
	}
	if f.rules["ses_parent"] != nil {
		t.Errorf("the parent's rules changed: %v", f.rules["ses_parent"])
	}
}

// A chat that isn't shared starts and forks its session as before.
func TestUnsharedChatIsLeftAlone(t *testing.T) {
	f := useFakeSessions(t)
	sharedChatDB(t, "c3", false)
	if got, fork, err := prepareSession("c3", "", false, "/w", false, false); got != "" || fork || err != nil {
		t.Errorf("new chat: %q, %v, %v", got, fork, err)
	}
	if got, fork, err := prepareSession("c3", "ses_parent", true, "/w", false, false); got != "ses_parent" || !fork || err != nil {
		t.Errorf("side chat: %q, %v, %v", got, fork, err)
	}
	if r := f.take(); r != "" {
		t.Errorf("asked opencode: %s", r)
	}
}

// When the rule can't be applied, a shared chat's turn doesn't run; another
// chat's goes ahead.
func TestSharedChatFailsClosed(t *testing.T) {
	f := useFakeSessions(t)
	sharedChatDB(t, "c4", true)
	f.fail = errors.New("opencode is down")
	if _, _, err := prepareSession("c4", "ses_4", false, "/w", false, false); err == nil {
		t.Error("a shared chat ran without the rule")
	}
	if _, _, err := prepareSession("c4", "", false, "/w", false, false); err == nil {
		t.Error("a shared chat's first turn ran without the rule")
	}
	db.SetSessionShared("c4", false)
	if got, _, err := prepareSession("c4", "ses_4", false, "/w", false, false); err != nil || got != "ses_4" {
		t.Errorf("an unshared chat: %q, %v", got, err)
	}
}

// A guest's turn in a shared chat runs in the session KWA made with the rule,
// and a turn whose rule can't be applied doesn't start opencode.
func TestSharedChatTurnRunsInTheRestrictedSession(t *testing.T) {
	invocations := fakeOpencodeRecordingArgs(t)
	f := useFakeSessions(t)
	cfg := config.SessionConfig{Backend: config.BackendOpencode, Workdir: config.Workspace, Model: "anthropic/claude-sonnet-4-5", Yolo: true}
	if err := db.CreateSession("c5", cfg); err != nil {
		t.Fatal(err)
	}
	db.SetSessionShared("c5", true)
	t.Cleanup(func() { Streams.Delete("c5"); ClearQueue("c5") })

	events, _ := runOpencodeStream("c5", "what did we decide?", cfg, nil, Author{ID: "g1", Name: "Sam"}, "")
	for range events {
	}
	own := db.GetOpencodeSession("c5")
	if !reflect.DeepEqual(f.rules[own], deny) {
		t.Fatalf("session %q rules %v", own, f.rules[own])
	}
	args := invocationWith(t, invocations, "what did we decide?")
	if !strings.Contains(args, "--session\n"+own+"\n") {
		t.Errorf("the turn didn't run in the restricted session:\n%s", args)
	}

	f.fail = errors.New("opencode is down")
	appliedRules.Delete(own)
	var errText string
	events, _ = runOpencodeStream("c5", "second turn zq7", cfg, nil, Author{ID: "g1", Name: "Sam"}, "")
	for e := range events {
		if e.Kind == "error" {
			errText = e.Text
		}
	}
	if invocationWith(t, invocations, "second turn zq7") != "" || !strings.Contains(errText, "wasn't sent") {
		t.Errorf("the turn ran without its rule; error %q", errText)
	}
}

// A scheduled run's session reads notes and reminders but can't change them.
func TestScheduledRunsCantWriteReminders(t *testing.T) {
	f := useFakeSessions(t)
	sharedChatDB(t, "c5", false)
	got, _, err := prepareSession("c5", "", false, "/w", true, false)
	want := []opencodev2.PermissionRule{
		{Action: "recall_reminder_add", Resource: "*", Effect: "deny"},
		{Action: "recall_reminder_update", Resource: "*", Effect: "deny"},
		{Action: "recall_memory_remember", Resource: "*", Effect: "deny"},
		{Action: "recall_memory_forget", Resource: "*", Effect: "deny"},
	}
	if err != nil || got == "" || !reflect.DeepEqual(f.rules[got], want) {
		t.Fatalf("scheduled run %q (%v): rules %v", got, err, f.rules[got])
	}
}

// In a shared chat the rules change with who wrote the turn: a guest gets
// none of the recall server's tools, the owner keeps all but the lookups.
func TestSharedChatRulesFollowTheAuthor(t *testing.T) {
	f := useFakeSessions(t)
	sharedChatDB(t, "c6", true)
	f.rules["ses_6"] = nil
	prepareSession("c6", "ses_6", false, "/w", false, true)
	if !reflect.DeepEqual(f.rules["ses_6"], deny) {
		t.Errorf("guest's turn: %v", f.rules["ses_6"])
	}
	prepareSession("c6", "ses_6", false, "/w", false, false)
	if !reflect.DeepEqual(f.rules["ses_6"], ownerDeny) {
		t.Errorf("owner's turn: %v", f.rules["ses_6"])
	}
}
