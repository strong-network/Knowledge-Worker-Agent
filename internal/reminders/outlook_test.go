// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package reminders

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/db"
)

// fakeCalendar answers as Outlook Calendar's server does: a sentence, the
// event as JSON, a correlation ID; and an error for an event that's gone.
type fakeCalendar struct {
	calls  []string
	events map[string]map[string]any
	made   int
	down   error
}

func useCalendar(t *testing.T) *fakeCalendar {
	t.Helper()
	f := &fakeCalendar{events: map[string]map[string]any{}}
	of, oc, ol := findCalendar, callTool, runLater
	findCalendar = func() (string, bool) { return "m365-calendar", true }
	callTool = f.call
	runLater = func(fn func()) { fn() }
	t.Cleanup(func() {
		findCalendar, callTool, runLater = of, oc, ol
		outlookFailed = map[string]time.Time{}
	})
	return f
}

func (f *fakeCalendar) call(_ context.Context, name, tool string, args map[string]any) (string, bool, error) {
	if f.down != nil {
		return "", false, f.down
	}
	b, _ := json.Marshal(args)
	f.calls = append(f.calls, tool+" "+string(b))
	id, _ := args["eventId"].(string)
	switch tool {
	case "CreateEvent":
		f.made++
		id = fmt.Sprintf("ev%d", f.made)
		f.events[id] = args
		e, _ := json.Marshal(map[string]any{"id": id, "subject": args["subject"]})
		return "Event created successfully.\n" + string(e) + " CorrelationId: c1, TimeStamp: t", false, nil
	case "UpdateEvent":
		if f.events[id] == nil {
			return "Error: Error executing tool: The specified object was not found in the store. CorrelationId: c2", true, nil
		}
		for k, v := range args {
			f.events[id][k] = v
		}
		return "Event updated successfully. {}", false, nil
	case "DeleteEventById":
		if f.events[id] == nil {
			return "Error: Error executing tool: Event is no longer on the calendar (already cancelled or deleted).", true, nil
		}
		delete(f.events, id)
		return "Event deleted successfully. CorrelationId: c3", false, nil
	}
	return "unknown tool", true, nil
}

func (f *fakeCalendar) last() string {
	if len(f.calls) == 0 {
		return ""
	}
	return f.calls[len(f.calls)-1]
}

// The user's answer adds an event, which follows the reminder: moved when
// it's snoozed or edited, deleted when it's deleted before its time, made
// again when that's undone. One the user deleted in Outlook stays deleted.
func TestOutlookEventFollowsTheReminder(t *testing.T) {
	setup(t, time.Date(2026, 11, 23, 10, 0, 0, 0, zurich))
	f := useCalendar(t)

	v, err := Add(AddRequest{Text: "Send the report", RemindAt: "2026-11-24T09:00"})
	if err != nil || len(f.calls) != 0 {
		t.Fatalf("asked nothing yet, so nothing goes to Outlook: %v %v", err, f.calls)
	}
	v, err = SetOutlook(v.ID, true, "")
	if err != nil || v.Outlook != choiceAdd || v.OutlookError != "" {
		t.Fatalf("add: %+v %v", v, err)
	}
	for _, want := range []string{`CreateEvent `, `"subject":"Reminder: Send the report"`, `"startDateTime":"2026-11-24T08:00:00"`,
		`"endDateTime":"2026-11-24T08:15:00"`, `"timeZone":"UTC"`, `"isOnlineMeeting":false`, `"showAs":"free"`, `"attendeeEmails":[]`} {
		if !strings.Contains(f.last(), want) {
			t.Errorf("create lacks %s: %s", want, f.last())
		}
	}
	if OutlookSetting() != OutlookAsk {
		t.Errorf("after the first answer the setting is %q", OutlookSetting())
	}

	Update(v.ID, UpdateRequest{Action: "snooze", RemindAt: "2026-11-24T10:00"})
	if !strings.Contains(f.last(), `UpdateEvent {"endDateTime":"2026-11-24T09:15:00","eventId":"ev1"`) {
		t.Errorf("snooze: %s", f.last())
	}
	text := "Send the weekly report"
	Update(v.ID, UpdateRequest{Action: "edit", Text: &text})
	if !strings.Contains(f.last(), `"subject":"Reminder: Send the weekly report"`) {
		t.Errorf("edit: %s", f.last())
	}
	n := len(f.calls)
	Update(v.ID, UpdateRequest{Action: "edit", Text: &text})
	if len(f.calls) != n {
		t.Errorf("an edit that changes nothing called Outlook: %s", f.last())
	}
	Update(v.ID, UpdateRequest{Action: "cancel"})
	if f.last() != `DeleteEventById {"eventId":"ev1"}` || len(f.events) != 0 {
		t.Errorf("delete: %s", f.last())
	}
	Update(v.ID, UpdateRequest{Action: "restore"})
	if !strings.HasPrefix(f.last(), "CreateEvent ") || f.events["ev2"] == nil {
		t.Errorf("undo: %s", f.last())
	}

	delete(f.events, "ev2") // the user deletes it in Outlook
	Update(v.ID, UpdateRequest{Action: "snooze", RemindAt: "2026-11-25T09:00"})
	r := db.GetReminder(v.ID)
	if r.Outlook != choiceGone || r.OutlookEvent != "" {
		t.Errorf("deleted in Outlook: %+v", r)
	}
	n = len(f.calls)
	Update(v.ID, UpdateRequest{Action: "snooze", RemindAt: "2026-11-26T09:00"})
	if len(f.calls) != n {
		t.Errorf("an event the user deleted came back: %s", f.last())
	}
}

// With Always, a new reminder goes to Outlook. An event whose time has come
// stays: done after its time deletes nothing, and a repeating reminder's next
// occurrence gets an event of its own.
func TestOutlookAlwaysAndEventsThatCame(t *testing.T) {
	setup(t, time.Date(2026, 11, 23, 10, 0, 0, 0, zurich))
	f := useCalendar(t)
	SetOutlookSetting(OutlookAlways)

	v, _ := Add(AddRequest{Text: "Stand-up notes", RemindAt: "2026-11-24T09:00", Repeat: "daily"})
	if !strings.HasPrefix(f.last(), "CreateEvent ") || v.Outlook != choiceAdd {
		t.Fatalf("always: %+v %v", v, f.calls)
	}
	clock(t, time.Date(2026, 11, 24, 9, 30, 0, 0, zurich))
	Tick()
	n := len(f.calls)
	Update(v.ID, UpdateRequest{Action: "done"})
	if len(f.calls) != n+1 || !strings.Contains(f.last(), `"startDateTime":"2026-11-25T08:00:00"`) || len(f.events) != 2 {
		t.Errorf("next occurrence: %v", f.calls[n:])
	}

	once, _ := Add(AddRequest{Text: "Call Sam", RemindAt: "2026-11-24T11:00"})
	clock(t, time.Date(2026, 11, 24, 11, 5, 0, 0, zurich))
	n = len(f.calls)
	Update(once.ID, UpdateRequest{Action: "done"})
	if len(f.calls) != n {
		t.Errorf("done after its time touched the event: %s", f.last())
	}

	findCalendar = func() (string, bool) { return "", false }
	n = len(f.calls)
	if v, _ := Add(AddRequest{Text: "Water plants", RemindAt: "2026-11-25T09:00"}); v.Outlook != "" || len(f.calls) != n {
		t.Errorf("always without the calendar: %+v", v)
	}
	if _, err := SetOutlook(once.ID, true, ""); !errors.Is(err, ErrNoCalendar) {
		t.Errorf("adding without the calendar: %v", err)
	}
}

// A failed call is said on the reminder, and the tick tries again after a
// while. Never and Not this one make no event.
func TestOutlookRetryAndNo(t *testing.T) {
	at := time.Date(2026, 11, 23, 10, 0, 0, 0, zurich)
	setup(t, at)
	f := useCalendar(t)
	v, _ := Add(AddRequest{Text: "Book flights", RemindAt: "2026-11-24T09:00"})

	f.down = errors.New("connection reset")
	v, err := SetOutlook(v.ID, true, OutlookAlways)
	if err != nil || v.OutlookError == "" || OutlookSetting() != OutlookAlways {
		t.Fatalf("a failed add: %+v %v", v, err)
	}
	f.down = nil
	clock(t, at.Add(time.Minute))
	Tick()
	if len(f.calls) != 0 {
		t.Errorf("tried again too soon: %v", f.calls)
	}
	clock(t, at.Add(retryOutlook+time.Minute))
	Tick()
	if r := db.GetReminder(v.ID); len(f.calls) != 1 || r.OutlookEvent == "" || r.OutlookError != "" {
		t.Errorf("tried again: %v %+v", f.calls, r)
	}

	// Not this one, for a reminder Always added, takes its event out again.
	w, _ := Add(AddRequest{Text: "Renew passport", RemindAt: "2026-11-24T09:00"})
	if w, _ = SetOutlook(w.ID, false, OutlookNever); w.Outlook != choiceSkip || OutlookSetting() != OutlookNever ||
		f.last() != `DeleteEventById {"eventId":"ev2"}` {
		t.Errorf("never: %+v %s", w, f.last())
	}
	n := len(f.calls)
	Add(AddRequest{Text: "Pay rent", RemindAt: "2026-11-24T09:00"})
	if len(f.calls) != n {
		t.Errorf("Never made an event: %v", f.calls[n:])
	}
}
