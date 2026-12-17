// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package reminders

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/db"
)

func TestMain(m *testing.M) {
	home, _ := os.MkdirTemp("", "reminders-home-")
	os.Setenv("HOME", home)
	os.Setenv("KWA_HOME", filepath.Join(home, "Knowledge_Worker_Agent"))
	os.Setenv("KWA_DB_BACKUP", "off")
	code := m.Run()
	os.RemoveAll(home)
	os.Exit(code)
}

var zurich, _ = time.LoadLocation("Europe/Zurich")

// setup opens a database, sets the owner's zone and stops the clock at at.
func setup(t *testing.T, at time.Time) {
	t.Helper()
	if err := db.Init(filepath.Join(t.TempDir(), "kwa.db")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	if err := SetZone("Europe/Zurich"); err != nil {
		t.Fatal(err)
	}
	clock(t, at)
	RecallOn = func() bool { return true }
}

func clock(t *testing.T, at time.Time) {
	t.Helper()
	orig := now
	now = func() time.Time { return at }
	t.Cleanup(func() { now = orig })
}

func remindAt(t *testing.T, v View) time.Time {
	t.Helper()
	r, err := time.Parse(time.RFC3339, v.RemindAt)
	if err != nil {
		t.Fatal(err)
	}
	return r.In(zurich)
}

// Without a remind time: 9:00 the day before a due date, an hour before a due
// time, or the next of those that hasn't passed. A time that has passed is
// refused, so the agent asks.
func TestRemindTimes(t *testing.T) {
	// Sunday 22 November 2026, 20:00 in Zurich.
	setup(t, time.Date(2026, 11, 22, 20, 0, 0, 0, zurich))
	cases := []struct {
		req  AddRequest
		want time.Time
	}{
		{AddRequest{Text: "Deck", Due: "2026-11-24"}, time.Date(2026, 11, 23, 9, 0, 0, 0, zurich)},
		{AddRequest{Text: "Call", Due: "2026-11-23T14:30"}, time.Date(2026, 11, 23, 13, 30, 0, 0, zurich)},
		// Tomorrow's 9:00 the day before is today's, gone: 9:00 on the day.
		{AddRequest{Text: "Report", Due: "2026-11-23"}, time.Date(2026, 11, 23, 9, 0, 0, 0, zurich)},
		{AddRequest{Text: "Soon", Due: "2026-11-22T20:30"}, time.Date(2026, 11, 22, 20, 30, 0, 0, zurich)},
		{AddRequest{Text: "Log", RemindAt: "2026-11-25T08:15"}, time.Date(2026, 11, 25, 8, 15, 0, 0, zurich)},
		{AddRequest{Text: "Day", RemindAt: "2026-11-26"}, time.Date(2026, 11, 26, 9, 0, 0, 0, zurich)},
	}
	for _, c := range cases {
		v, err := Add(c.req)
		if err != nil {
			t.Errorf("%s: %v", c.req.Text, err)
			continue
		}
		if got := remindAt(t, v); !got.Equal(c.want) {
			t.Errorf("%s: reminds %v, want %v", c.req.Text, got, c.want)
		}
		if v.State != Pending || v.TimeZone != "Europe/Zurich" {
			t.Errorf("%s: %+v", c.req.Text, v.Reminder)
		}
	}
	for _, bad := range []AddRequest{
		{Text: "Gone", RemindAt: "2026-11-22T08:00"},
		{Text: "Nothing"},
		{Due: "2026-11-24"},
		{Text: "Monthly", Due: "2026-11-24", Repeat: "monthly"},
	} {
		if _, err := Add(bad); err == nil {
			t.Errorf("%+v was added", bad)
		}
	}
}

// A weekly reminder stays at 9:00 local when the clocks change.
func TestRepeatKeepsLocalTimeAcrossClockChange(t *testing.T) {
	// Monday 19 October 2026, 8:00, summer time; clocks go back on 25 October.
	setup(t, time.Date(2026, 10, 19, 8, 0, 0, 0, zurich))
	v, err := Add(AddRequest{Text: "Status", RemindAt: "2026-10-19T09:00", Repeat: "weekly"})
	if err != nil {
		t.Fatal(err)
	}
	clock(t, time.Date(2026, 10, 19, 9, 30, 0, 0, zurich))
	v, err = Update(v.ID, UpdateRequest{Action: "done"})
	if err != nil {
		t.Fatal(err)
	}
	if got := remindAt(t, v); got.Hour() != 9 || got.Day() != 26 || v.State != Pending {
		t.Errorf("next: %v %s", got, v.State)
	}
	if _, off := remindAt(t, v).Zone(); off != 3600 {
		t.Errorf("next is in summer time: offset %d", off)
	}
}

// The tick makes a reminder due at its time, and moves a repeating one that's
// still due to its latest occurrence, to notify again.
func TestTick(t *testing.T) {
	setup(t, time.Date(2026, 11, 23, 8, 0, 0, 0, zurich))
	once, _ := Add(AddRequest{Text: "Once", RemindAt: "2026-11-23T09:00"})
	daily, _ := Add(AddRequest{Text: "Daily", RemindAt: "2026-11-23T08:30", Repeat: "daily"})

	clock(t, time.Date(2026, 11, 23, 9, 0, 0, 0, zurich))
	Tick()
	if r := db.GetReminder(once.ID); r.State != Due {
		t.Errorf("once at its time: %s", r.State)
	}
	if !db.ClaimReminderNotice(daily.ID) || db.ClaimReminderNotice(daily.ID) {
		t.Error("a due reminder's notice is claimed once")
	}

	clock(t, time.Date(2026, 11, 25, 10, 0, 0, 0, zurich))
	Tick()
	r := db.GetReminder(daily.ID)
	at, _ := time.Parse(time.RFC3339, r.RemindAt)
	if r.State != Due || !at.Equal(time.Date(2026, 11, 25, 8, 30, 0, 0, zurich)) || r.NotifiedAt != "" {
		t.Errorf("daily two days on: %s at %v, notified %q", r.State, at.In(zurich), r.NotifiedAt)
	}
	if v := view(*db.GetReminder(once.ID), now()); !v.Overdue {
		t.Error("once, two days on, isn't overdue")
	}
}

// Snooze, cancel and done take effect at once, and Undo puts back the last
// change.
func TestUpdateAndUndo(t *testing.T) {
	setup(t, time.Date(2026, 11, 23, 10, 0, 0, 0, zurich))
	v, _ := Add(AddRequest{Text: "Review the log", RemindAt: "2026-11-23T09:59"})
	if v.State != Due {
		t.Fatalf("a time just passed is due at once: %s", v.State)
	}
	s, err := Update(v.ID, UpdateRequest{Action: "snooze", RemindAt: "2026-11-24T09:00"})
	if err != nil || s.State != Snoozed {
		t.Fatalf("snooze: %v %v", s.State, err)
	}
	back, err := Update(v.ID, UpdateRequest{Action: "restore"})
	if err != nil || back.State != Due || back.RemindAt != v.RemindAt {
		t.Fatalf("undo snooze: %+v %v", back.Reminder, err)
	}
	if c, _ := Update(v.ID, UpdateRequest{Action: "cancel"}); c.State != Cancelled {
		t.Errorf("cancel: %s", c.State)
	}
	if len(Open()) != 0 {
		t.Error("a cancelled reminder is open")
	}
	Update(v.ID, UpdateRequest{Action: "restore"})
	text := "Review the migration log"
	e, err := Update(v.ID, UpdateRequest{Action: "edit", Text: &text})
	if err != nil || e.Text != text || e.State != Due {
		t.Errorf("edit: %+v %v", e.Reminder, err)
	}
	if d, _ := Update(v.ID, UpdateRequest{Action: "done"}); d.State != Done {
		t.Errorf("done: %s", d.State)
	}
	if _, err := Update(v.ID, UpdateRequest{Action: "move", RemindAt: "2026-11-20T09:00"}); err == nil {
		t.Error("moved to a time that has passed")
	}
	if _, err := Update("nope", UpdateRequest{Action: "done"}); err != ErrNotFound {
		t.Errorf("missing: %v", err)
	}
}

// The block says the user's local time and names today's and overdue
// reminders; a scheduled run is told it can only list them.
func TestBlock(t *testing.T) {
	setup(t, time.Date(2026, 11, 23, 8, 0, 0, 0, zurich))
	Add(AddRequest{Text: "Prepare the deck", RemindAt: "2026-11-23T09:00"})
	Add(AddRequest{Text: "Next week", RemindAt: "2026-11-30T09:00"})
	clock(t, time.Date(2026, 11, 24, 8, 0, 0, 0, zurich))
	sam, _ := Add(AddRequest{Text: "Call Sam", RemindAt: "2026-11-24T15:00"})
	Tick()

	text, ids := Block(false, true)
	for _, want := range []string{"Tuesday 24 November 2026, 08:00, Europe/Zurich", "tools.recall.reminder_add",
		"Prepare the deck (overdue since Mon 23 Nov)", "Call Sam (15:00)"} {
		if !strings.Contains(text, want) {
			t.Errorf("block lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "Next week") || len(ids) != 2 || ids[1] != sam.ID {
		t.Errorf("due today: %v\n%s", ids, text)
	}
	if run, _ := Block(true, true); strings.Contains(run, "reminder_add") || !strings.Contains(run, "reminder_list") {
		t.Errorf("a scheduled run is told to add reminders:\n%s", run)
	}
	if off, _ := Block(false, false); strings.Contains(off, "tools.recall") || !strings.Contains(off, "Call Sam") {
		t.Errorf("with the recall server off:\n%s", off)
	}
}
