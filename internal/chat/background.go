// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package chat

import (
	"context"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/opencodev2"
)

// Background work in a turn.
//
// The agent can start work that goes on while it replies: a shell command run
// in the background, a subagent. Before `opencode run` ends, it waits for the
// jobs its turn started, prints a background_wait event naming them, and then
// lets the model answer their results, so a turn can hold two replies. A job
// that never ends, such as a web server, keeps the turn waiting. Stopping a
// turn (ActiveProcess.Kill) sends `opencode run` a SIGTERM, which cancels the
// session and the jobs it waits for; an interrupt alone ends neither, since
// the turn is already idle.
//
// A turn waits on background jobs for a limited time in all: an hour in a
// chat, since its tab may be closed with nobody to stop it, and less in a
// scheduled run, whose outcome the scheduler waits for. Then KWA cancels the
// jobs it waits for, and the model is told and finishes the turn.

// BackgroundJob is one job a turn waits for: kind "shell" or "subagent", and
// a title, such as the command.
type BackgroundJob struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Title string `json:"title"`
}

// backgroundJobs reads the jobs of a background_wait event.
func backgroundJobs(obj map[string]any) []BackgroundJob {
	list, _ := obj["jobs"].([]any)
	jobs := make([]BackgroundJob, 0, len(list))
	for _, item := range list {
		j, ok := item.(map[string]any)
		if !ok {
			continue
		}
		job := BackgroundJob{ID: strOr(j, "id"), Kind: strOr(j, "kind"), Title: strings.TrimSpace(strOr(j, "title"))}
		if job.ID != "" {
			jobs = append(jobs, job)
		}
	}
	return jobs
}

// chatWaitLimit is how long, in all, a chat's turn waits for background jobs.
var chatWaitLimit = 60 * time.Minute

// backgroundWaitLimit is how long, in all, a scheduled run's turn waits for
// background jobs: less than the scheduler waits for the run's outcome, so the
// model has time to answer once the jobs are cancelled.
var backgroundWaitLimit = 20 * time.Minute

// cancelBackgroundJob cancels one job on opencode's server. A var so tests
// need no server.
var cancelBackgroundJob = opencodev2.CancelJob

// waitBudget limits how long a turn waits for background jobs. Each
// background_wait starts the clock, and the next step stops it; when the
// turn's budget runs out during a wait, the jobs of that wait are cancelled.
type waitBudget struct {
	sessionID string
	limit     time.Duration
	mu        sync.Mutex
	left      time.Duration
	since     time.Time
	timer     *time.Timer
}

// newWaitBudget returns the budget of a turn: a scheduled run's when
// unattended, a chat's otherwise.
func newWaitBudget(sessionID string, unattended bool) *waitBudget {
	limit := chatWaitLimit
	if unattended {
		limit = backgroundWaitLimit
	}
	return &waitBudget{sessionID: sessionID, limit: limit, left: limit}
}

// start begins a wait for jobs, ending any wait still open.
func (b *waitBudget) start(jobs []BackgroundJob) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.stopLocked()
	if len(jobs) == 0 {
		return
	}
	b.since = time.Now()
	b.timer = time.AfterFunc(max(b.left, 0), func() { b.cancel(jobs) })
}

// stop ends the wait, keeping what's left of the budget for the next one.
func (b *waitBudget) stop() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.stopLocked()
}

func (b *waitBudget) stopLocked() {
	if b.timer == nil {
		return
	}
	b.timer.Stop()
	b.timer = nil
	b.left -= time.Since(b.since)
}

func (b *waitBudget) cancel(jobs []BackgroundJob) {
	log.Printf("[opencode-v2] session=%s: the turn waited %s for background jobs; cancelling %d",
		b.sessionID, b.limit, len(jobs))
	for _, j := range jobs {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		if err := cancelBackgroundJob(ctx, j.ID); err != nil {
			log.Printf("[opencode-v2] session=%s: could not cancel %s job %s: %v", b.sessionID, j.Kind, j.ID, err)
		}
		cancel()
	}
}
