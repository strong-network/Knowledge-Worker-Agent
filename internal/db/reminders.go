// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package db

import (
	"time"
)

// Reminder is a reminder the user asked for. RemindAt, FirstAt and DueAt are
// RFC 3339 in TimeZone; DueAt may be a date alone (YYYY-MM-DD).
//
//   - State: pending | due | snoozed | done | cancelled.
//   - Repeat: none | daily | weekdays | weekly; FirstAt anchors the series.
//   - Prev: the reminder as it was before its last change, as JSON, for Undo.
//   - Outlook: the user's choice for an Outlook event: "" (not asked), add,
//     skip, or gone (they deleted it in Outlook). OutlookEvent is the event
//     KWA made, OutlookSynced what it last wrote to it.
type Reminder struct {
	ID         string `json:"id"`
	Text       string `json:"text"`
	RemindAt   string `json:"remind_at"`
	FirstAt    string `json:"first_at,omitempty"`
	DueAt      string `json:"due_at,omitempty"`
	TimeZone   string `json:"time_zone"`
	Repeat     string `json:"repeat"`
	State      string `json:"state"`
	SessionID  string `json:"session_id,omitempty"`
	TurnID     string `json:"turn_id,omitempty"`
	NotifiedAt string `json:"notified_at,omitempty"`
	Prev       string `json:"-"`
	CreatedAt  string `json:"created_at"`
	UpdatedAt  string `json:"updated_at"`

	Outlook       string `json:"outlook,omitempty"`
	OutlookEvent  string `json:"-"`
	OutlookSynced string `json:"-"`
	OutlookError  string `json:"outlook_error,omitempty"`
}

const reminderColumns = `id, text, remind_at, first_at, due_at, time_zone, repeat, state, session_id, turn_id, notified_at, prev, created_at, updated_at,
	outlook, outlook_event, outlook_synced, outlook_error`

func scanReminder(row rowScanner) (*Reminder, error) {
	var r Reminder
	err := row.Scan(&r.ID, &r.Text, &r.RemindAt, &r.FirstAt, &r.DueAt, &r.TimeZone, &r.Repeat, &r.State,
		&r.SessionID, &r.TurnID, &r.NotifiedAt, &r.Prev, &r.CreatedAt, &r.UpdatedAt,
		&r.Outlook, &r.OutlookEvent, &r.OutlookSynced, &r.OutlookError)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// CreateReminder inserts a reminder.
func CreateReminder(r Reminder) error {
	_, err := DB.Exec(`INSERT INTO reminders (id, text, remind_at, first_at, due_at, time_zone, repeat, state, session_id, turn_id, outlook)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		r.ID, r.Text, r.RemindAt, r.FirstAt, r.DueAt, r.TimeZone, r.Repeat, r.State, r.SessionID, r.TurnID, r.Outlook)
	return err
}

// GetReminder returns one reminder, or nil.
func GetReminder(id string) *Reminder {
	r, err := scanReminder(DB.QueryRow(`SELECT `+reminderColumns+` FROM reminders WHERE id = ?`, id))
	if err != nil {
		return nil
	}
	return r
}

// UpdateReminder writes a reminder's changeable fields, keeping prev for Undo.
func UpdateReminder(r Reminder) error {
	_, err := DB.Exec(`UPDATE reminders SET text = ?, remind_at = ?, first_at = ?, due_at = ?, repeat = ?, state = ?,
		notified_at = ?, prev = ?, updated_at = ? WHERE id = ?`,
		r.Text, r.RemindAt, r.FirstAt, r.DueAt, r.Repeat, r.State, r.NotifiedAt, r.Prev,
		time.Now().UTC().Format(time.RFC3339), r.ID)
	return err
}

// SetReminderOutlook writes a reminder's Outlook event alone, so it never
// undoes a change made to the reminder meanwhile.
func SetReminderOutlook(id, choice, event, synced, failure string) error {
	_, err := DB.Exec(`UPDATE reminders SET outlook = ?, outlook_event = ?, outlook_synced = ?, outlook_error = ? WHERE id = ?`,
		choice, event, synced, failure, id)
	return err
}

// ListOutlookReminders returns the reminders that want an Outlook event or
// still have one.
func ListOutlookReminders() []Reminder {
	return queryReminders(`SELECT ` + reminderColumns + ` FROM reminders WHERE outlook = 'add' OR outlook_event != '' ORDER BY remind_at`)
}

// ListReminders returns the reminders in the given states, or all when none
// are given, oldest remind time first. Never returns nil.
func ListReminders(states ...string) []Reminder {
	q := `SELECT ` + reminderColumns + ` FROM reminders`
	args := []any{}
	if len(states) > 0 {
		q += ` WHERE state IN (?` + repeatString(",?", len(states)-1) + `)`
		for _, s := range states {
			args = append(args, s)
		}
	}
	return queryReminders(q+` ORDER BY remind_at, id`, args...)
}

// ListChatReminders returns the reminders added in a chat, in any state.
func ListChatReminders(sessionID string) []Reminder {
	return queryReminders(`SELECT `+reminderColumns+` FROM reminders WHERE session_id = ? ORDER BY created_at, id`, sessionID)
}

func queryReminders(q string, args ...any) []Reminder {
	rows, err := DB.Query(q, args...)
	if err != nil {
		return []Reminder{}
	}
	defer rows.Close()
	out := []Reminder{}
	for rows.Next() {
		if r, err := scanReminder(rows); err == nil {
			out = append(out, *r)
		}
	}
	return out
}

func repeatString(s string, n int) string {
	out := ""
	for i := 0; i < n; i++ {
		out += s
	}
	return out
}

// ClaimReminderNotice marks a reminder notified, once: it reports whether this
// call did, so only one window notifies.
func ClaimReminderNotice(id string) bool {
	res, err := DB.Exec(`UPDATE reminders SET notified_at = ? WHERE id = ? AND notified_at = '' AND state = 'due'`,
		time.Now().UTC().Format(time.RFC3339), id)
	if err != nil {
		return false
	}
	n, _ := res.RowsAffected()
	return n == 1
}

// DeleteOldReminders removes the done and cancelled reminders last changed
// before the cutoff.
func DeleteOldReminders(before time.Time) {
	DB.Exec(`DELETE FROM reminders WHERE state IN ('done', 'cancelled') AND julianday(updated_at) < julianday(?)`,
		before.UTC().Format("2006-01-02 15:04:05"))
}

// AnyReminders reports whether a reminder was ever added, in any state.
func AnyReminders() bool {
	var exists bool
	if DB.QueryRow(`SELECT EXISTS (SELECT 1 FROM reminders)`).Scan(&exists) == nil && exists {
		return true
	}
	_, ever := metaGet(remindersUsedKey)
	return ever
}

// remindersUsedKey records that a reminder was added, for when they've all
// been removed since.
const remindersUsedKey = "reminders_used"

// MarkRemindersUsed records that a reminder was added.
func MarkRemindersUsed() { metaSet(remindersUsedKey, "1") }
