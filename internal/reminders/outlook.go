// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package reminders

// Reminders in Outlook: when the user wants it, Knowledge Worker Agent adds a
// short event to their Outlook calendar at a reminder's time, so the reminder
// reaches them even while the workspace is stopped. KWA makes the call itself,
// with the Microsoft sign-in it holds for the Outlook Calendar connector, and
// moves or deletes the event as the reminder changes. It touches only events
// it made, and the agent's Access setting for the calendar doesn't change.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/connectoraccess"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/db"
)

// The setting, on Today. Before the user first answers, it's "": the chat
// asks with all four choices, then with two.
const (
	OutlookAsk    = "ask"
	OutlookAlways = "always"
	OutlookNever  = "never"
	outlookKey    = "reminders_outlook"
)

// A reminder's answer.
const (
	choiceAdd  = "add"
	choiceSkip = "skip"
	// choiceGone: the user deleted the event in Outlook; KWA leaves it so.
	choiceGone = "gone"
)

const (
	eventLength    = 15 * time.Minute
	outlookTimeout = 60 * time.Second
	// retryOutlook is how long a failed call waits before the tick tries again.
	retryOutlook = 5 * time.Minute
)

// Stand-ins that tests replace.
var (
	findCalendar = calendarConnector
	callTool     = connectoraccess.CallTool
	runLater     = func(f func()) { go f() }
)

// ErrNoCalendar answers adding to Outlook while KWA can't.
var ErrNoCalendar = errors.New("Outlook Calendar isn't connected")

// calendarConnector returns the Outlook Calendar connector KWA can add events
// with: turned on, in a Microsoft sign-in KWA holds that works, and not capped
// at reading by its configuration.
func calendarConnector() (string, bool) {
	name, ok := connectoraccess.Microsoft("mcp_CalendarTools")
	if !ok || connectoraccess.Capped(name) {
		return "", false
	}
	return name, true
}

// OutlookSetting returns the user's setting, or "" before their first answer.
func OutlookSetting() string {
	v, _ := db.GetAppMeta(outlookKey)
	return v
}

// SetOutlookSetting sets it.
func SetOutlookSetting(v string) error {
	switch v {
	case OutlookAsk, OutlookAlways, OutlookNever:
		return db.SetAppMeta(outlookKey, v)
	}
	return fmt.Errorf("setting %q isn't always, ask or never", v)
}

// OutlookStatus is what the page needs to offer Outlook.
type OutlookStatus struct {
	Available bool   `json:"available"`
	Setting   string `json:"setting"`
}

// Outlook returns whether reminders can go to Outlook now, and the setting.
func Outlook() OutlookStatus {
	_, ok := findCalendar()
	return OutlookStatus{Available: ok, Setting: OutlookSetting()}
}

// alwaysAdd tells whether a new reminder goes to Outlook without asking.
func alwaysAdd() bool {
	if OutlookSetting() != OutlookAlways {
		return false
	}
	_, ok := findCalendar()
	return ok
}

// SetOutlook records the user's answer for one reminder, and with setting,
// sets that too. Adding makes the event before it returns, so the chat can
// say whether it worked.
func SetOutlook(id string, add bool, setting string) (View, error) {
	r := db.GetReminder(id)
	if r == nil {
		return View{}, ErrNotFound
	}
	if add {
		if _, ok := findCalendar(); !ok {
			return View{}, ErrNoCalendar
		}
	}
	if setting != "" {
		if err := SetOutlookSetting(setting); err != nil {
			return View{}, err
		}
	} else if OutlookSetting() == "" {
		// Answered once: from now on the chat asks with two choices.
		db.SetAppMeta(outlookKey, OutlookAsk)
	}
	choice := choiceSkip
	if add {
		choice = choiceAdd
	}
	if err := db.SetReminderOutlook(id, choice, r.OutlookEvent, r.OutlookSynced, ""); err != nil {
		return View{}, err
	}
	syncOutlook(id)
	return view(*db.GetReminder(id), now()), nil
}

// OutlookFailing counts the reminders whose last change to their Outlook
// event failed.
func OutlookFailing() int {
	n := 0
	for _, r := range db.ListOutlookReminders() {
		if r.OutlookError != "" {
			n++
		}
	}
	return n
}

// What a reminder's event needs.
const (
	keepEvent   = ""
	createEvent = "create"
	moveEvent   = "move"
	deleteEvent = "delete"
)

// signature is what an event says of its reminder: its time and its text.
func signature(r db.Reminder) string {
	t, err := time.Parse(time.RFC3339, r.RemindAt)
	if err != nil {
		return ""
	}
	return t.UTC().Format(time.RFC3339) + "|" + r.Text
}

// eventStart is when the event KWA last wrote starts.
func eventStart(r db.Reminder) (time.Time, bool) {
	at, _, _ := strings.Cut(r.OutlookSynced, "|")
	t, err := time.Parse(time.RFC3339, at)
	return t, err == nil
}

// plan says what a reminder's event needs at at. An event that has started
// stays as it is: it's the record of a reminder that came. One for a time to
// come is made, moved with its reminder, or deleted when the reminder is done
// or deleted before then.
func plan(r db.Reminder, at time.Time) string {
	remind, err := time.Parse(time.RFC3339, r.RemindAt)
	if err != nil {
		return keepEvent
	}
	open := r.State == Pending || r.State == Due || r.State == Snoozed
	start, ok := eventStart(r)
	upcoming := r.OutlookEvent != "" && ok && start.After(at)
	switch {
	case r.Outlook == choiceAdd && open && remind.After(at):
		if !upcoming {
			return createEvent
		}
		if r.OutlookSynced != signature(r) {
			return moveEvent
		}
	case upcoming:
		return deleteEvent
	}
	return keepEvent
}

var (
	outlookMu sync.Mutex
	// outlookFailed keeps when a reminder's last call failed.
	outlookFailed = map[string]time.Time{}
)

// syncOutlook brings a reminder's event in line with the reminder, one
// reminder at a time, so two changes never make two events.
func syncOutlook(id string) {
	outlookMu.Lock()
	defer outlookMu.Unlock()
	r := db.GetReminder(id)
	if r == nil {
		return
	}
	err := reconcile(*r)
	if err == nil {
		delete(outlookFailed, id)
		return
	}
	outlookFailed[id] = now()
	log.Printf("[reminders] Outlook event for %s: %v", id, err)
	db.SetReminderOutlook(id, r.Outlook, r.OutlookEvent, r.OutlookSynced, failure(err))
}

// failure is what the page says when a call failed.
func failure(err error) string {
	switch {
	case errors.Is(err, ErrNoCalendar), errors.Is(err, connectoraccess.ErrNoToken):
		return "Outlook Calendar isn't connected."
	case errors.Is(err, context.DeadlineExceeded):
		return "Outlook didn't answer."
	}
	return "Outlook didn't accept the change."
}

// syncLater syncs a changed reminder's event in the background.
func syncLater(r db.Reminder) {
	if r.Outlook != "" || r.OutlookEvent != "" {
		runLater(func() { syncOutlook(r.ID) })
	}
}

// retryOutlookEvents syncs the events that need it, after a failure has
// waited: a call that failed, or a change made while the calendar was away.
func retryOutlookEvents(at time.Time) {
	for _, r := range db.ListOutlookReminders() {
		if plan(r, at) == keepEvent {
			continue
		}
		outlookMu.Lock()
		last, failed := outlookFailed[r.ID]
		outlookMu.Unlock()
		if failed && at.Sub(last) < retryOutlook {
			continue
		}
		syncOutlook(r.ID)
	}
}

// reconcile makes the call plan asks for.
func reconcile(r db.Reminder) error {
	action := plan(r, now())
	if action == keepEvent {
		if r.OutlookError != "" {
			return db.SetReminderOutlook(r.ID, r.Outlook, r.OutlookEvent, r.OutlookSynced, "")
		}
		return nil
	}
	name, ok := findCalendar()
	if !ok {
		return ErrNoCalendar
	}
	ctx, cancel := context.WithTimeout(context.Background(), outlookTimeout)
	defer cancel()
	switch action {
	case createEvent:
		args := eventArgs(r)
		args["attendeeEmails"] = []string{}
		args["bodyContent"] = "Added by Knowledge Worker Agent."
		args["bodyContentType"] = "Text"
		// A reminder, not a meeting: no Teams link, no invitation, not busy.
		args["isOnlineMeeting"] = false
		args["showAs"] = "free"
		args["sensitivity"] = "private"
		args["responseRequested"] = false
		args["allowNewTimeProposals"] = false
		text, failed, err := callTool(ctx, name, "CreateEvent", args)
		if err != nil {
			return err
		}
		event := eventID(text)
		if failed || event == "" {
			return fmt.Errorf("CreateEvent: %s", shortText(text))
		}
		return db.SetReminderOutlook(r.ID, r.Outlook, event, signature(r), "")
	case moveEvent:
		args := eventArgs(r)
		args["eventId"] = r.OutlookEvent
		text, failed, err := callTool(ctx, name, "UpdateEvent", args)
		if err != nil {
			return err
		}
		if failed && gone(text) {
			return db.SetReminderOutlook(r.ID, choiceGone, "", "", "")
		}
		if failed {
			return fmt.Errorf("UpdateEvent: %s", shortText(text))
		}
		return db.SetReminderOutlook(r.ID, r.Outlook, r.OutlookEvent, signature(r), "")
	case deleteEvent:
		text, failed, err := callTool(ctx, name, "DeleteEventById", map[string]any{"eventId": r.OutlookEvent})
		if err != nil {
			return err
		}
		if failed && !gone(text) {
			return fmt.Errorf("DeleteEventById: %s", shortText(text))
		}
		// Undo brings a deleted reminder back, and its event with it.
		return db.SetReminderOutlook(r.ID, r.Outlook, "", "", "")
	}
	return nil
}

// eventArgs is the event's title and time: a short event at the remind time,
// in UTC, which Outlook shows in the user's own zone.
func eventArgs(r db.Reminder) map[string]any {
	start, _ := time.Parse(time.RFC3339, r.RemindAt)
	start = start.UTC()
	const layout = "2006-01-02T15:04:05"
	return map[string]any{
		"subject":       "Reminder: " + r.Text,
		"startDateTime": start.Format(layout),
		"endDateTime":   start.Add(eventLength).Format(layout),
		"timeZone":      "UTC",
	}
}

// eventID finds the new event's ID in CreateEvent's answer: a sentence, then
// the event as JSON, then the request's correlation ID.
func eventID(text string) string {
	i := strings.Index(text, "{")
	if i < 0 {
		return ""
	}
	var e struct {
		ID string `json:"id"`
	}
	if json.NewDecoder(strings.NewReader(text[i:])).Decode(&e) != nil {
		return ""
	}
	return e.ID
}

// gone tells an answer saying the event isn't in the calendar any more: the
// user deleted it in Outlook.
func gone(text string) bool {
	t := strings.ToLower(text)
	return strings.Contains(t, "not found") || strings.Contains(t, "no longer on the calendar")
}

// shortText keeps a failure's text short for the log.
func shortText(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if len(text) > 200 {
		text = text[:200] + "…"
	}
	return text
}
