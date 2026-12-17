// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"github.com/strong-network/Knowledge-Worker-Agent/internal/db"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/diagnostics"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/memory"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/reminders"
)

// assistantCounts is Diagnostics' view of memory and reminders: counts only.
func assistantCounts() diagnostics.Assistant {
	a := diagnostics.Assistant{Memory: "on"}
	switch {
	case !memory.Available():
		a.Memory = "off_admin"
	case !memory.On():
		a.Memory = "off"
	}
	for _, e := range db.ListMemory(memory.Active, memory.Proposed) {
		switch {
		case e.State == memory.Proposed:
			a.NotesProposed++
		case e.Origin == memory.OriginUser:
			a.NotesAdded++
		case e.Origin == memory.OriginAsked:
			a.NotesAsked++
		default:
			a.NotesLearned++
		}
	}
	a.Changes = len(memory.History())
	a.ReadFailing, a.ReadError = memory.ReadFailures()
	a.Reminders = len(reminders.Open())
	st := reminders.Outlook()
	a.Outlook, a.OutlookConnected = st.Setting, st.Available
	a.OutlookFailing = reminders.OutlookFailing()
	a.Profile, a.ProfileError = memory.MicrosoftStatus()
	return a
}
