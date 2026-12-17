// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"testing"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/db"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/env/envtest"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/memory"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/reminders"
)

// Diagnostics counts notes by where they came from, and the open reminders.
func TestAssistantCounts(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("KWA_HOME", t.TempDir())
	envtest.Clear(t, "KWA_MEMORY")
	setupServerTestDB(t)
	memory.Add(memory.Preference, "Write in UK English.")
	memory.Remember(memory.RememberRequest{Text: "Prefers short answers.", Kind: memory.Preference})
	db.CreateMemory(db.MemoryEntry{Kind: memory.Fact, Text: "Works on reporting.", Origin: memory.OriginAgent, State: memory.Active})
	db.CreateMemory(db.MemoryEntry{Kind: memory.Preference, Text: "Write in US English.", Origin: memory.OriginAgent, State: memory.Proposed})
	reminders.SetZone("Europe/Zurich")
	if _, err := reminders.Add(reminders.AddRequest{Text: "Send the report", RemindAt: "2099-01-05T09:00"}); err != nil {
		t.Fatal(err)
	}

	a := assistantCounts()
	if a.Memory != "on" || a.NotesAdded != 1 || a.NotesAsked != 1 || a.NotesLearned != 1 || a.NotesProposed != 1 || a.Reminders != 1 {
		t.Errorf("counts: %+v", a)
	}
	memory.SetOn(false)
	if a := assistantCounts(); a.Memory != "off" {
		t.Errorf("switched off: %q", a.Memory)
	}
}
