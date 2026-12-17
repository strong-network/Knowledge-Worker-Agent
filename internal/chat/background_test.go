// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package chat

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/config"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/db"
)

// A turn that ran a command in the background, as opencode 2.5.1 printed it:
// the reply, the wait, and the answer to the command's result.
const (
	bgReply  = `{"type":"text","timestamp":1796977143398,"sessionID":"ses_bg","part":{"id":"prt_1","sessionID":"ses_bg","messageID":"msg_1","type":"text","text":"started"}}`
	bgWait   = `{"type":"background_wait","timestamp":1796977143408,"sessionID":"ses_bg","jobs":[{"id":"sh_2642f2bec001Uw7snv6vdV5yYJ","kind":"shell","title":"sleep 15 && echo finished"}]}`
	bgAnswer = `{"type":"text","timestamp":1796977158740,"sessionID":"ses_bg","part":{"id":"prt_2","sessionID":"ses_bg","messageID":"msg_2","type":"text","text":"The command finished and its output was: ` + "`finished`" + `"}}`
)

func TestBackgroundWaitIsParsed(t *testing.T) {
	ev := ParseOpencodeJSONL(bgWait)
	if ev == nil || ev.Kind != "background_wait" || ev.SessionID != "ses_bg" {
		t.Fatalf("event = %+v", ev)
	}
	want := BackgroundJob{ID: "sh_2642f2bec001Uw7snv6vdV5yYJ", Kind: "shell", Title: "sleep 15 && echo finished"}
	if len(ev.Jobs) != 1 || ev.Jobs[0] != want {
		t.Fatalf("jobs = %+v", ev.Jobs)
	}
}

// The answer to a background job's result is a new paragraph, not glued onto
// the reply before it, and the browser hears what the turn waits for.
func TestBackgroundWaitStartsANewParagraph(t *testing.T) {
	saved, frames := runTurn(t, []*Event{
		ParseOpencodeJSONL(bgReply),
		ParseOpencodeJSONL(bgWait),
		{Kind: "step"},
		ParseOpencodeJSONL(bgAnswer),
	}, nil)
	if want := "started\n\nThe command finished and its output was: `finished`"; saved != want {
		t.Errorf("saved %q, want %q", saved, want)
	}
	var jobs []BackgroundJob
	for _, f := range frames {
		if f["type"] == "background_wait" {
			jobs, _ = f["jobs"].([]BackgroundJob)
		}
	}
	if len(jobs) != 1 || jobs[0].Title != "sleep 15 && echo finished" {
		t.Errorf("background_wait frame jobs = %+v", jobs)
	}
}

func stubCancel(t *testing.T, limit time.Duration) <-chan string {
	t.Helper()
	cancelled := make(chan string, 8)
	prevCancel, prevLimit := cancelBackgroundJob, backgroundWaitLimit
	cancelBackgroundJob = func(_ context.Context, id string) error { cancelled <- id; return nil }
	backgroundWaitLimit = limit
	t.Cleanup(func() { cancelBackgroundJob, backgroundWaitLimit = prevCancel, prevLimit })
	return cancelled
}

func TestWaitBudget(t *testing.T) {
	cancelled := stubCancel(t, 100*time.Millisecond)
	b := newWaitBudget("s", true)

	// A wait that ends in time cancels nothing.
	b.start([]BackgroundJob{{ID: "quick"}})
	b.stop()

	// One that doesn't, cancels its jobs.
	b.start([]BackgroundJob{{ID: "server"}})
	select {
	case id := <-cancelled:
		if id != "server" {
			t.Fatalf("cancelled %q, want server", id)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a wait past the limit cancelled nothing")
	}
	b.stop()

	// With the turn's budget spent, the next wait's jobs are cancelled at once.
	start := time.Now()
	b.start([]BackgroundJob{{ID: "again"}})
	select {
	case id := <-cancelled:
		if id != "again" || time.Since(start) > 80*time.Millisecond {
			t.Fatalf("cancelled %q after %s", id, time.Since(start))
		}
	case <-time.After(2 * time.Second):
		t.Fatal("a wait after the budget was spent cancelled nothing")
	}
	b.stop()
	select {
	case id := <-cancelled:
		t.Fatalf("cancelled %q, which ended in time", id)
	default:
	}
}

// runBackgroundTurn runs a turn against a fake opencode that replies, waits
// for a background job until it's cancelled (or 3 s pass), then answers. A
// scheduled run's limit is 50 ms, a chat's chatLimit.
func runBackgroundTurn(t *testing.T, unattended bool, chatLimit time.Duration) (text string, cancelled []string) {
	t.Helper()
	useFakeSessions(t) // a scheduled run's turn sets session rules first
	tmp := t.TempDir()
	if err := db.Init(filepath.Join(tmp, "test.db")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	folder := filepath.Join(tmp, "chat")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(tmp, "cancelled")
	var mu sync.Mutex
	prevCancel, prevLimit, prevChat := cancelBackgroundJob, backgroundWaitLimit, chatWaitLimit
	cancelBackgroundJob = func(_ context.Context, id string) error {
		mu.Lock()
		cancelled = append(cancelled, id)
		mu.Unlock()
		return os.WriteFile(marker, []byte(id), 0o644)
	}
	backgroundWaitLimit, chatWaitLimit = 50*time.Millisecond, chatLimit
	t.Cleanup(func() { cancelBackgroundJob, backgroundWaitLimit, chatWaitLimit = prevCancel, prevLimit, prevChat })

	first, second := filepath.Join(tmp, "first.jsonl"), filepath.Join(tmp, "second.jsonl")
	if err := os.WriteFile(first, []byte(bgReply+"\n"+bgWait+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(second, []byte(`{"type":"step_start","sessionID":"ses_bg"}`+"\n"+bgAnswer+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(tmp, "opencode")
	script := "#!/bin/sh\n" +
		"case \"$1\" in --version) echo 'opencode v2.2.5'; exit 0;; serve) exit 1;; esac\n" +
		"cat " + first + "\n" +
		"i=0; while [ ! -f " + marker + " ] && [ $i -lt 30 ]; do sleep 0.1; i=$((i+1)); done\n" +
		"cat " + second + "\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KWA_OPENCODE_AUTO_UPDATE", "false")
	t.Setenv("KWA_HOME", filepath.Join(tmp, "home"))
	t.Setenv("KWA_OPENCODE_INSTALL_DIR", filepath.Join(tmp, "install"))
	prevEnsured, prevBin, prevWS := opencodeEnsured, config.OpencodeBin, config.Workspace
	opencodeEnsured = false
	t.Cleanup(func() { opencodeEnsured, config.OpencodeBin, config.Workspace = prevEnsured, prevBin, prevWS })
	config.Workspace, config.OpencodeBin = tmp, bin

	cfg := config.SessionConfig{Backend: config.BackendOpencode, Workdir: folder, Model: "github-copilot/claude-sonnet-5.5", Yolo: true}
	if err := db.CreateSession("bg-test", cfg); err != nil {
		t.Fatal(err)
	}
	cfg.Unattended = unattended
	events, _ := RunStream("bg-test", "hello", cfg)
	var b strings.Builder
	timeout := time.After(30 * time.Second)
	for done := false; !done; {
		select {
		case ev, ok := <-events:
			if !ok {
				done = true
				break
			}
			if ev.Kind == "chunk" {
				b.WriteString(ev.Text + "|")
			}
		case <-timeout:
			t.Fatal("timed out waiting for the fake opencode stream")
		}
	}
	mu.Lock()
	defer mu.Unlock()
	return b.String(), cancelled
}

// A turn cancels the jobs it has waited on past its limit, and the model's
// answer still arrives: a scheduled run's limit is shorter than a chat's.
func TestTurnsCancelBackgroundJobsPastTheirLimit(t *testing.T) {
	text, cancelled := runBackgroundTurn(t, true, time.Hour)
	if len(cancelled) != 1 || cancelled[0] != "sh_2642f2bec001Uw7snv6vdV5yYJ" {
		t.Errorf("scheduled run cancelled %v, want the waiting job", cancelled)
	}
	if !strings.Contains(text, "The command finished") {
		t.Errorf("chunks %q, want the answer after the cancel", text)
	}

	if _, cancelled = runBackgroundTurn(t, false, time.Hour); len(cancelled) != 0 {
		t.Errorf("a chat cancelled %v before its own limit", cancelled)
	}
	if _, cancelled = runBackgroundTurn(t, false, 50*time.Millisecond); len(cancelled) != 1 {
		t.Errorf("a chat past its limit cancelled %v, want the waiting job", cancelled)
	}
}

// A prompt sent right after a stop, while the stopped `opencode run` still
// handles its SIGTERM, waits for it: Stop reaches the new turn, and the
// stopped reply is saved before the new prompt.
func TestSendRightAfterStopKeepsOrderAndProcess(t *testing.T) {
	tmp := t.TempDir()
	if err := db.Init(filepath.Join(tmp, "test.db")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	folder := filepath.Join(tmp, "chat")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	release := filepath.Join(tmp, "release")
	text := func(s string) string {
		return `'{"type":"text","sessionID":"ses_stop","part":{"type":"text","text":"` + s + `"}}'`
	}
	// The message, on stdin, ends with the prompt; a title runs as an agent.
	bin := filepath.Join(tmp, "opencode")
	script := "#!/bin/sh\n" +
		"case \"$1\" in --version) echo 'opencode v2.5.1'; exit 0;; serve) exit 1;; esac\n" +
		"case \" $* \" in *\" --agent \"*) exit 0;; esac\n" +
		"msg=$(cat)\n" +
		"case \"$msg\" in *two)\n" +
		"  printf '%s\\n' " + text("second") + "\n" +
		"  i=0; while [ ! -f " + release + " ] && [ $i -lt 100 ]; do sleep 0.05; i=$((i+1)); done\n" +
		"  exit 0;;\n" +
		"esac\n" +
		"trap 'sleep 0.5; exit 143' TERM\n" +
		"printf '%s\\n' " + text("first") + "\n" +
		"while :; do sleep 0.05; done\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KWA_OPENCODE_AUTO_UPDATE", "false")
	t.Setenv("KWA_HOME", filepath.Join(tmp, "home"))
	t.Setenv("KWA_OPENCODE_INSTALL_DIR", filepath.Join(tmp, "install"))
	prevEnsured, prevBin, prevWS := opencodeEnsured, config.OpencodeBin, config.Workspace
	opencodeEnsured = false
	t.Cleanup(func() { opencodeEnsured, config.OpencodeBin, config.Workspace = prevEnsured, prevBin, prevWS })
	config.Workspace, config.OpencodeBin = tmp, bin

	const sid = "stop-send"
	cfg := config.SessionConfig{Backend: config.BackendOpencode, Workdir: folder, Model: "github-copilot/claude-sonnet-5.5", Yolo: true, Temporary: true}
	if err := db.CreateSession(sid, cfg); err != nil {
		t.Fatal(err)
	}
	saw := func(s *Stream, want string) {
		t.Helper()
		for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(20 * time.Millisecond) {
			frames, _ := s.Snapshot()
			for _, f := range frames {
				if f["type"] == "chunk" && f["text"] == want {
					return
				}
			}
		}
		t.Fatalf("the turn never showed %q", want)
	}

	first, _ := SendOrEnqueue(sid, "one", cfg)
	saw(first, "first")
	if !StopSession(sid) {
		t.Fatal("Stop found no process for the first turn")
	}
	second, queued := SendOrEnqueue(sid, "two", cfg)
	if second == nil || queued != nil {
		t.Fatal("the prompt after a stop was queued")
	}
	saw(second, "second")
	if _, ok := Procs.Load(sid); !ok {
		t.Fatal("the second turn's process isn't where Stop looks for it")
	}
	if err := os.WriteFile(release, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	waitForLastTurn(sid)

	var got []string
	for _, m := range db.GetMessages(sid) {
		got = append(got, m.Role+":"+m.Content)
	}
	if want := "user:one|assistant:first|user:two|assistant:second"; strings.Join(got, "|") != want {
		t.Errorf("messages %q, want %q", strings.Join(got, "|"), want)
	}
}

// Stopping a turn gives `opencode run` a SIGTERM, so it can cancel the jobs
// the turn waits for, and still kills one that doesn't end.
func TestKillSendsTERMFirst(t *testing.T) {
	dir := t.TempDir()
	marker, ready := filepath.Join(dir, "signal"), filepath.Join(dir, "ready")
	cmd := exec.Command("sh", "-c", "trap 'echo TERM > "+marker+"; exit 143' TERM; touch "+ready+"; while :; do sleep 0.05; done")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if !waitForFile(t, ready, 5*time.Second) {
		t.Fatal("the script didn't start")
	}
	aborted := false
	(&ActiveProcess{Cmd: cmd, Abort: func() { aborted = true }}).Kill()
	_ = cmd.Wait()
	if got, _ := os.ReadFile(marker); strings.TrimSpace(string(got)) != "TERM" || !aborted {
		t.Fatalf("signal %q, aborted %v; want TERM and the turn interrupted", got, aborted)
	}

	prev := killGrace
	killGrace = 100 * time.Millisecond
	t.Cleanup(func() { killGrace = prev })
	stubbornReady := filepath.Join(dir, "stubborn-ready")
	stubborn := exec.Command("sh", "-c", "trap '' TERM; touch "+stubbornReady+"; while :; do sleep 0.05; done")
	if err := stubborn.Start(); err != nil {
		t.Fatal(err)
	}
	if !waitForFile(t, stubbornReady, 5*time.Second) {
		t.Fatal("the script didn't start")
	}
	(&ActiveProcess{Cmd: stubborn}).Kill()
	exited := make(chan struct{})
	go func() { _ = stubborn.Wait(); close(exited) }()
	select {
	case <-exited:
	case <-time.After(5 * time.Second):
		_ = stubborn.Process.Kill()
		t.Fatal("a run that ignores SIGTERM was not killed")
	}
}
