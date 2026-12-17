// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package reminders

import (
	"errors"
	"fmt"
	"strings"
	"time"

	// The zones come with the binary, so reminders don't depend on the image's.
	_ "time/tzdata"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/db"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/scheduledtasks"
)

// zoneKey is where the owner's time zone is kept: the browser's, saved when
// the app loads.
const zoneKey = "time_zone"

// now is the clock; tests replace it.
var now = time.Now

// Zone returns the owner's time zone: the browser's, else the workspace's.
func Zone() *time.Location {
	if name, ok := db.GetAppMeta(zoneKey); ok && name != "" {
		if loc, err := time.LoadLocation(name); err == nil {
			return loc
		}
	}
	return time.Local
}

// SetZone saves the owner's time zone, an IANA name such as Europe/Zurich.
func SetZone(name string) error {
	name = strings.TrimSpace(name)
	if name == "" || name == "Local" {
		return errors.New("a time zone is an IANA name, such as Europe/Zurich")
	}
	if _, err := time.LoadLocation(name); err != nil {
		return fmt.Errorf("unknown time zone %q", name)
	}
	if cur, ok := db.GetAppMeta(zoneKey); ok && cur == name {
		return nil
	}
	return db.SetAppMeta(zoneKey, name)
}

// zoneName is a location's name as stored with a reminder.
func zoneName(loc *time.Location) string {
	if loc == time.Local {
		return ""
	}
	return loc.String()
}

// location reads a reminder's stored zone.
func location(name string) *time.Location {
	if name == "" {
		return time.Local
	}
	if loc, err := time.LoadLocation(name); err == nil {
		return loc
	}
	return time.Local
}

// parseWhen reads a time the agent or the page gives, in loc: a date
// (YYYY-MM-DD), a local time (YYYY-MM-DDTHH:MM, with seconds or a space if
// it likes) or RFC 3339 with an offset. dateOnly says it was a date.
func parseWhen(s string, loc *time.Location) (t time.Time, dateOnly bool, err error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return time.Time{}, false, errors.New("empty")
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.In(loc), false, nil
	}
	if t, err := time.ParseInLocation("2006-01-02", s, loc); err == nil {
		return t, true, nil
	}
	for _, layout := range []string{"2006-01-02T15:04", "2006-01-02T15:04:05", "2006-01-02 15:04", "2006-01-02 15:04:05"} {
		if t, err := time.ParseInLocation(layout, s, loc); err == nil {
			return t, false, nil
		}
	}
	return time.Time{}, false, fmt.Errorf("%q isn't a date (YYYY-MM-DD) or a local time (YYYY-MM-DDTHH:MM)", s)
}

// defaultRemind is when to remind about something due at due, unless the
// user said: for a day, 9:00 the day before; for a time, an hour before. When
// that has passed, the first of the later choices that hasn't, else now.
func defaultRemind(due time.Time, dateOnly bool, at time.Time) time.Time {
	var choices []time.Time
	if dateOnly {
		y, m, d := due.Date()
		choices = []time.Time{
			time.Date(y, m, d-1, 9, 0, 0, 0, due.Location()),
			time.Date(y, m, d, 9, 0, 0, 0, due.Location()),
		}
	} else {
		choices = []time.Time{due.Add(-time.Hour), due}
	}
	for _, c := range choices {
		if c.After(at) {
			return c
		}
	}
	return at.Truncate(time.Minute)
}

// validRepeat reads a repeat, "" meaning none.
func validRepeat(r string) (string, bool) {
	r = strings.ToLower(strings.TrimSpace(r))
	if r == "" {
		return scheduledtasks.RepeatNone, true
	}
	return r, scheduledtasks.ValidRepeat(r)
}

// nextOccurrence is a repeating reminder's first occurrence after after.
func nextOccurrence(first time.Time, repeat string, after time.Time) (time.Time, bool) {
	if repeat == scheduledtasks.RepeatNone {
		return time.Time{}, false
	}
	return scheduledtasks.NextRun(first, repeat, after)
}

// say writes a time for people and the agent: "Mon 24 Nov 2026, 09:00".
func say(t time.Time) string { return t.Format("Mon 2 Jan 2006, 15:04") }

// sayDue writes a due date or time.
func sayDue(due string, loc *time.Location) string {
	t, dateOnly, err := parseWhen(due, loc)
	if err != nil {
		return ""
	}
	if dateOnly {
		return t.Format("Mon 2 Jan 2006")
	}
	return say(t)
}
