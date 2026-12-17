// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

// Package reminders keeps the reminders the user asks the agent for: data
// with a time and a state, not a sentence the model has to remember. The
// agent adds and changes them through the recall server's tools, the Today
// page shows them, a minute tick marks them due, and they can go to the
// user's Outlook calendar (outlook.go).
package reminders

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/chat"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/db"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/scheduledtasks"
)

// States.
const (
	Pending   = "pending"
	Due       = "due"
	Snoozed   = "snoozed"
	Done      = "done"
	Cancelled = "cancelled"
)

// openStates are the reminders still to do.
var openStates = []string{Pending, Due, Snoozed}

// maxText bounds a reminder's text.
const maxText = 300

// keep is how long a done or deleted reminder stays, for Undo.
const keep = 30 * 24 * time.Hour

// ErrNotFound is a reminder that doesn't exist.
var ErrNotFound = errors.New("no such reminder")

// View is a reminder as the page and the agent see it.
type View struct {
	db.Reminder
	// When is the remind time, written out: "Mon 24 Nov 2026, 09:00".
	When string `json:"when"`
	// Due is when the thing itself is due, written out.
	Due string `json:"due,omitempty"`
	// Overdue: its remind time was on an earlier day, and it isn't done.
	Overdue bool `json:"overdue"`
}

func view(r db.Reminder, at time.Time) View {
	loc := location(r.TimeZone)
	v := View{Reminder: r}
	if t, err := time.Parse(time.RFC3339, r.RemindAt); err == nil {
		t = t.In(loc)
		v.When = say(t)
		y, m, d := at.In(loc).Date()
		open := r.State == Pending || r.State == Due || r.State == Snoozed
		v.Overdue = open && t.Before(time.Date(y, m, d, 0, 0, 0, 0, loc))
	}
	if r.DueAt != "" {
		v.Due = sayDue(r.DueAt, loc)
	}
	return v
}

// brief is a reminder as the agent's list shows it, small for its context.
type brief struct {
	ID      string `json:"id"`
	Text    string `json:"text"`
	When    string `json:"when"`
	Due     string `json:"due,omitempty"`
	Repeat  string `json:"repeat,omitempty"`
	State   string `json:"state"`
	Overdue bool   `json:"overdue,omitempty"`
}

func briefOf(v View) brief {
	b := brief{ID: v.ID, Text: v.Text, When: v.When, Due: v.Due, State: v.State, Overdue: v.Overdue}
	if v.Repeat != scheduledtasks.RepeatNone {
		b.Repeat = v.Repeat
	}
	return b
}

// AddRequest is a reminder to add. Times are the user's local times.
type AddRequest struct {
	Text string `json:"text"`
	// Due is when the thing itself is due: a date or a time.
	Due string `json:"due"`
	// RemindAt is when to remind; without it, the default for Due.
	RemindAt string `json:"remind_at"`
	Repeat   string `json:"repeat"`
	// Dir is the folder of the recall server that sent it, which names the
	// chat whose turn is running there.
	Dir string `json:"dir"`
}

// oneLine keeps a reminder's text to one line.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// Add adds a reminder and says where it came from.
func Add(req AddRequest) (View, error) {
	text := oneLine(req.Text)
	if text == "" {
		return View{}, errors.New("text is required: what to remind the user of")
	}
	if r := []rune(text); len(r) > maxText {
		text = string(r[:maxText-1]) + "…"
	}
	repeat, ok := validRepeat(req.Repeat)
	if !ok {
		return View{}, fmt.Errorf("repeat %q isn't daily, weekdays or weekly; other patterns aren't possible yet", req.Repeat)
	}
	loc := Zone()
	at := now().In(loc)

	var due time.Time
	var dueDay bool
	dueAt := ""
	if strings.TrimSpace(req.Due) != "" {
		t, day, err := parseWhen(req.Due, loc)
		if err != nil {
			return View{}, fmt.Errorf("due: %w", err)
		}
		due, dueDay = t, day
		if day {
			dueAt = t.Format("2006-01-02")
		} else {
			dueAt = t.Format(time.RFC3339)
		}
	}
	var remind time.Time
	switch {
	case strings.TrimSpace(req.RemindAt) != "":
		t, day, err := parseWhen(req.RemindAt, loc)
		if err != nil {
			return View{}, fmt.Errorf("remind_at: %w", err)
		}
		if day {
			t = t.Add(9 * time.Hour)
		}
		remind = t
	case dueAt != "":
		remind = defaultRemind(due, dueDay, at)
	default:
		return View{}, errors.New("give due, remind_at or both, as the user's local times")
	}
	first := remind
	if remind.Before(at.Add(-time.Minute)) {
		if repeat == scheduledtasks.RepeatNone {
			return View{}, fmt.Errorf("%s has passed; it's %s now. Ask the user for a time to come", say(remind), say(at))
		}
		remind, _ = nextOccurrence(first, repeat, at)
	}

	r := db.Reminder{
		ID:       chat.NewUUID(),
		Text:     text,
		RemindAt: remind.Format(time.RFC3339),
		DueAt:    dueAt,
		TimeZone: zoneName(loc),
		Repeat:   repeat,
		State:    Pending,
	}
	if repeat != scheduledtasks.RepeatNone {
		r.FirstAt = first.Format(time.RFC3339)
	}
	if req.Dir != "" {
		r.SessionID, r.TurnID = chat.TurnIn(req.Dir)
	}
	if alwaysAdd() {
		r.Outlook = choiceAdd
	}
	advance(&r, now())
	r.CreatedAt = now().UTC().Format(time.RFC3339)
	r.UpdatedAt = r.CreatedAt
	if err := db.CreateReminder(r); err != nil {
		return View{}, err
	}
	db.MarkRemindersUsed()
	syncLater(r)
	v := view(r, now())
	if r.SessionID != "" {
		chat.AppendToTurn(r.SessionID, map[string]any{"type": "reminder_set", "reminder": v})
	}
	return v, nil
}

// UpdateRequest changes a reminder.
//
//   - done: a repeating one moves to its next occurrence.
//   - move, snooze: to RemindAt.
//   - edit: Text, RemindAt and Repeat, each when given.
//   - cancel: deletes it, kept for a while for Undo.
//   - restore: undoes the last change.
type UpdateRequest struct {
	Action   string  `json:"action"`
	RemindAt string  `json:"remind_at"`
	Text     *string `json:"text"`
	Repeat   *string `json:"repeat"`
}

// snapshot is what Undo puts back.
type snapshot struct {
	Text       string `json:"text"`
	RemindAt   string `json:"remind_at"`
	FirstAt    string `json:"first_at"`
	DueAt      string `json:"due_at"`
	Repeat     string `json:"repeat"`
	State      string `json:"state"`
	NotifiedAt string `json:"notified_at"`
}

func snap(r db.Reminder) string {
	b, _ := json.Marshal(snapshot{r.Text, r.RemindAt, r.FirstAt, r.DueAt, r.Repeat, r.State, r.NotifiedAt})
	return string(b)
}

// Update changes a reminder.
func Update(id string, req UpdateRequest) (View, error) {
	cur := db.GetReminder(id)
	if cur == nil {
		return View{}, ErrNotFound
	}
	r := *cur
	at := now()
	loc := location(r.TimeZone)
	before := snap(r)

	newTime := func(field string) (time.Time, error) {
		t, day, err := parseWhen(req.RemindAt, loc)
		if err != nil {
			return time.Time{}, fmt.Errorf("%s: %w", field, err)
		}
		if day {
			t = t.Add(9 * time.Hour)
		}
		if !t.After(at) {
			return time.Time{}, fmt.Errorf("%s has passed; it's %s now", say(t), say(at.In(loc)))
		}
		return t, nil
	}

	switch req.Action {
	case "done":
		next, ok := time.Time{}, false
		if r.Repeat != scheduledtasks.RepeatNone {
			if first, err := time.Parse(time.RFC3339, r.FirstAt); err == nil {
				after := at
				if t, err := time.Parse(time.RFC3339, r.RemindAt); err == nil && t.After(after) {
					after = t
				}
				next, ok = nextOccurrence(first.In(loc), r.Repeat, after)
			}
		}
		if ok {
			r.RemindAt, r.State = next.Format(time.RFC3339), Pending
		} else {
			r.State = Done
		}
		r.NotifiedAt = ""
	case "move", "snooze":
		t, err := newTime("remind_at")
		if err != nil {
			return View{}, err
		}
		r.RemindAt, r.State, r.NotifiedAt = t.Format(time.RFC3339), Pending, ""
		if req.Action == "snooze" {
			r.State = Snoozed
		}
	case "edit":
		if req.Text != nil {
			text := oneLine(*req.Text)
			if text == "" {
				return View{}, errors.New("text can't be empty")
			}
			if rs := []rune(text); len(rs) > maxText {
				text = string(rs[:maxText-1]) + "…"
			}
			r.Text = text
		}
		if strings.TrimSpace(req.RemindAt) != "" && req.RemindAt != r.RemindAt {
			t, err := newTime("remind_at")
			if err != nil {
				return View{}, err
			}
			r.RemindAt, r.NotifiedAt = t.Format(time.RFC3339), ""
			if r.State != Done && r.State != Cancelled {
				r.State = Pending
			}
			if r.Repeat != scheduledtasks.RepeatNone {
				r.FirstAt = r.RemindAt
			}
		}
		if req.Repeat != nil {
			repeat, ok := validRepeat(*req.Repeat)
			if !ok {
				return View{}, fmt.Errorf("repeat %q isn't daily, weekdays or weekly", *req.Repeat)
			}
			if repeat != r.Repeat {
				r.Repeat, r.FirstAt = repeat, ""
				if repeat != scheduledtasks.RepeatNone {
					r.FirstAt = r.RemindAt
				}
			}
		}
	case "cancel":
		r.State = Cancelled
	case "restore":
		var s snapshot
		if r.Prev == "" || json.Unmarshal([]byte(r.Prev), &s) != nil {
			return View{}, errors.New("there's nothing to undo")
		}
		r.Text, r.RemindAt, r.FirstAt, r.DueAt, r.Repeat, r.State, r.NotifiedAt =
			s.Text, s.RemindAt, s.FirstAt, s.DueAt, s.Repeat, s.State, s.NotifiedAt
	default:
		return View{}, fmt.Errorf("action %q isn't done, move, snooze, edit, cancel or restore", req.Action)
	}
	r.Prev = before
	advance(&r, at)
	if err := db.UpdateReminder(r); err != nil {
		return View{}, err
	}
	syncLater(r)
	return view(r, at), nil
}

// advance brings a reminder's state up to at: one whose time has come is
// due, and a repeating one that's due moves to its latest occurrence. It
// reports whether anything changed.
func advance(r *db.Reminder, at time.Time) bool {
	t, err := time.Parse(time.RFC3339, r.RemindAt)
	if err != nil {
		return false
	}
	changed := false
	if (r.State == Pending || r.State == Snoozed) && !t.After(at) {
		r.State = Due
		changed = true
	}
	if r.State == Due && r.Repeat != scheduledtasks.RepeatNone {
		first, err := time.Parse(time.RFC3339, r.FirstAt)
		if err != nil {
			return changed
		}
		loc := location(r.TimeZone)
		for {
			next, ok := nextOccurrence(first.In(loc), r.Repeat, t)
			if !ok || next.After(at) {
				break
			}
			t = next
			r.RemindAt, r.NotifiedAt = next.Format(time.RFC3339), ""
			changed = true
		}
	}
	return changed
}

// Tick marks reminders due, moves repeating ones on, tries Outlook events
// that failed again, and removes done and deleted ones past keeping.
func Tick() {
	at := now()
	for _, r := range db.ListReminders(openStates...) {
		if advance(&r, at) {
			db.UpdateReminder(r)
		}
	}
	retryOutlookEvents(at)
	db.DeleteOldReminders(at.Add(-keep))
}

// Open returns the reminders still to do.
func Open() []View {
	at := now()
	out := []View{}
	for _, r := range db.ListReminders(openStates...) {
		out = append(out, view(r, at))
	}
	return out
}

// Start ticks every minute.
func Start() {
	go func() {
		Tick()
		t := time.NewTicker(time.Minute)
		defer t.Stop()
		for range t.C {
			Tick()
		}
	}()
}
