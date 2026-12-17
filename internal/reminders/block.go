// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package reminders

import (
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/mcp"
)

// A chat's first turn carries a short block: the user's date, time and time
// zone, which opencode's prompt lacks, how to use the reminder tools, and the
// reminders due today. The memory package decides when (the first turn, and
// after opencode compacts the chat), and not in shared chats or guests' turns.

// maxDueText bounds the due-today line, about 100 tokens.
const maxDueText = 400

// RecallOn reports whether the recall server is on, so the agent has the
// reminder tools. Tests replace it.
var RecallOn = func() bool {
	on, found, err := mcp.IsEnabled("recall")
	return err == nil && found && on
}

// Block is the first-turn block, and the reminders it names. tools says the
// recall server is on.
func Block(unattended, tools bool) (string, []string) {
	loc := Zone()
	at := now().In(loc)
	zone := zoneName(loc)
	if zone == "" {
		zone = at.Format("MST")
	}
	var b strings.Builder
	b.WriteString("[System — date and reminders]\n")
	b.WriteString("Now: " + at.Format("Monday 2 January 2006, 15:04") + ", " + zone + " (the user's time zone).\n")
	if tools {
		if unattended {
			b.WriteString("Reminders: tools.recall.reminder_list lists the user's; this run can't change them.\n")
		} else {
			b.WriteString("Reminders: when the user asks for one, call tools.recall.reminder_add with their local times. " +
				"When they mention a dated commitment of their own, offer once to remind them. " +
				"To change one: tools.recall.reminder_list, then tools.recall.reminder_update.\n")
		}
	}
	due, ids := dueToday(at)
	if due != "" {
		b.WriteString("Due today: " + due + "\n")
	}
	b.WriteString("\n")
	return b.String(), ids
}

// dueToday lists the reminders whose time is today, and the overdue ones,
// earliest first, within maxDueText, and returns the IDs it names.
func dueToday(at time.Time) (string, []string) {
	y, m, d := at.Date()
	end := time.Date(y, m, d+1, 0, 0, 0, 0, at.Location())
	type item struct {
		t    time.Time
		text string
		id   string
	}
	items := []item{}
	for _, v := range Open() {
		t, err := time.Parse(time.RFC3339, v.RemindAt)
		if err != nil || !t.Before(end) {
			continue
		}
		t = t.In(at.Location())
		label := v.Text + " (" + t.Format("15:04") + ")"
		if v.Overdue {
			label = v.Text + " (overdue since " + t.Format("Mon 2 Jan") + ")"
		}
		items = append(items, item{t, label, v.ID})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].t.Before(items[j].t) })
	out := ""
	ids := []string{}
	for i, it := range items {
		next := it.text
		if out != "" {
			next = "; " + next
		}
		if len(out)+len(next) > maxDueText {
			out += "; and " + strconv.Itoa(len(items)-i) + " more (reminder_list)"
			break
		}
		out += next
		ids = append(ids, it.id)
	}
	return out, ids
}
