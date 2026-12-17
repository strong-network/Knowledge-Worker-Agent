// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package memory

// The user's Microsoft profile: their job title, department and manager,
// which KWA reads itself from Microsoft's People server with the Microsoft
// sign-in it holds, while that connector is on. It isn't a note: it comes
// with the profile notes (context.go), stays current, and the user can leave
// it out. It's read only while memory is on and the user hasn't left it out,
// and dropped when the connector is turned off or signed out.

import (
	"context"
	"encoding/json"
	"log"
	"strings"
	"sync"
	"time"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/connectoraccess"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/db"
)

const (
	peopleServer   = "mcp_MeServer"
	msProfileKey   = "memory_microsoft_profile"
	msUseKey       = "memory_microsoft_profile_use"
	msRefreshAfter = 24 * time.Hour
	msRetryAfter   = time.Hour
	msCheckEvery   = 5 * time.Minute
	msTimeout      = 30 * time.Second
	// msMaxField bounds each value, which goes into the agent's context.
	msMaxField = 120
)

// MicrosoftProfile is what KWA keeps of the user's Microsoft profile.
type MicrosoftProfile struct {
	Title        string `json:"title,omitempty"`
	Department   string `json:"department,omitempty"`
	Manager      string `json:"manager,omitempty"`
	ManagerTitle string `json:"manager_title,omitempty"`
	ReadAt       string `json:"read_at"`
}

func (p MicrosoftProfile) empty() bool {
	return p.Title == "" && p.Department == "" && p.Manager == ""
}

// Stand-ins that tests replace.
var (
	findPeople = func() (string, bool) { return connectoraccess.Microsoft(peopleServer) }
	callPeople = connectoraccess.CallTool
)

var (
	// refreshMu keeps one read at a time; msMu guards the two below.
	refreshMu  sync.Mutex
	msMu       sync.Mutex
	msTriedAt  time.Time
	msLastFail string
)

// UseMicrosoftProfile reports the user's switch, on unless they turned it off.
func UseMicrosoftProfile() bool {
	v, _ := db.GetAppMeta(msUseKey)
	return v != "off"
}

// SetUseMicrosoftProfile sets the switch. Off forgets the profile; on reads
// it again in the background.
func SetUseMicrosoftProfile(use bool) error {
	v := "on"
	if !use {
		v = "off"
	}
	if err := db.SetAppMeta(msUseKey, v); err != nil {
		return err
	}
	if !use {
		return db.SetAppMeta(msProfileKey, "")
	}
	msMu.Lock()
	msTriedAt = time.Time{}
	msMu.Unlock()
	go refreshMicrosoftProfile()
	return nil
}

// storedMicrosoftProfile returns the profile last read, if any.
func storedMicrosoftProfile() (MicrosoftProfile, bool) {
	v, ok := db.GetAppMeta(msProfileKey)
	if !ok || v == "" {
		return MicrosoftProfile{}, false
	}
	var p MicrosoftProfile
	if json.Unmarshal([]byte(v), &p) != nil || p.empty() {
		return MicrosoftProfile{}, false
	}
	return p, true
}

// MicrosoftView is the profile as the Memory page shows it.
type MicrosoftView struct {
	// Available: the People connector is on and signed in.
	Available bool              `json:"available"`
	Use       bool              `json:"use"`
	Profile   *MicrosoftProfile `json:"profile,omitempty"`
}

// Microsoft returns the profile and its switch.
func Microsoft() MicrosoftView {
	_, ok := findPeople()
	v := MicrosoftView{Available: ok, Use: UseMicrosoftProfile()}
	if p, ok := storedMicrosoftProfile(); ok {
		v.Profile = &p
	}
	return v
}

// MicrosoftStatus is Diagnostics' word for it: in use, off, not connected or
// not read, with why the last read failed.
func MicrosoftStatus() (string, string) {
	msMu.Lock()
	fail := msLastFail
	msMu.Unlock()
	_, connected := findPeople()
	_, read := storedMicrosoftProfile()
	switch {
	case !connected:
		return "not_connected", ""
	case !UseMicrosoftProfile():
		return "off", ""
	case read:
		return "in_use", ""
	}
	return "not_read", fail
}

// microsoftLine is the profile for the agent's context, or "".
func microsoftLine() string {
	if !UseMicrosoftProfile() {
		return ""
	}
	p, ok := storedMicrosoftProfile()
	if !ok {
		return ""
	}
	var fields []string
	if p.Title != "" {
		fields = append(fields, "job title: "+p.Title)
	}
	if p.Department != "" {
		fields = append(fields, "department: "+p.Department)
	}
	if p.Manager != "" {
		m := "manager: " + p.Manager
		if p.ManagerTitle != "" {
			m += " (" + p.ManagerTitle + ")"
		}
		fields = append(fields, m)
	}
	return "[The user's Microsoft profile — " + strings.Join(fields, "; ") + ".]\n"
}

// refreshMicrosoftProfile reads the profile when it's due: never read, read
// over a day ago, or a failed read an hour ago. It forgets it when the
// connector is gone, or memory or the switch is off.
func refreshMicrosoftProfile() {
	refreshMu.Lock()
	defer refreshMu.Unlock()
	name, ok := findPeople()
	if !ok || !On() || !UseMicrosoftProfile() {
		if _, had := storedMicrosoftProfile(); had {
			db.SetAppMeta(msProfileKey, "")
		}
		return
	}
	if p, ok := storedMicrosoftProfile(); ok {
		if t, err := time.Parse(time.RFC3339, p.ReadAt); err == nil && now().Sub(t) < msRefreshAfter {
			return
		}
	}
	msMu.Lock()
	wait := !msTriedAt.IsZero() && msLastFail != "" && now().Sub(msTriedAt) < msRetryAfter
	if !wait {
		msTriedAt = now()
	}
	msMu.Unlock()
	if wait {
		return
	}
	p, err := readMicrosoftProfile(name)
	msMu.Lock()
	msLastFail = ""
	if err != nil {
		msLastFail = shortError(err)
	}
	msMu.Unlock()
	if err != nil {
		log.Printf("[memory] Microsoft profile: %v", err)
		return
	}
	b, _ := json.Marshal(p)
	db.SetAppMeta(msProfileKey, string(b))
}

// readMicrosoftProfile asks Microsoft for the user's title and department,
// and their manager's name and title. A missing manager isn't a failure.
func readMicrosoftProfile(name string) (MicrosoftProfile, error) {
	ctx, cancel := context.WithTimeout(context.Background(), msTimeout)
	defer cancel()
	var me struct {
		JobTitle   string `json:"jobTitle"`
		Department string `json:"department"`
	}
	if err := peopleCall(ctx, name, "GetMyDetails", "jobTitle,department", &me); err != nil {
		return MicrosoftProfile{}, err
	}
	p := MicrosoftProfile{Title: field(me.JobTitle), Department: field(me.Department), ReadAt: now().UTC().Format(time.RFC3339)}
	var mgr struct {
		DisplayName string `json:"displayName"`
		JobTitle    string `json:"jobTitle"`
	}
	if err := peopleCall(ctx, name, "GetManagerDetails", "displayName,jobTitle", &mgr); err == nil {
		p.Manager, p.ManagerTitle = field(mgr.DisplayName), field(mgr.JobTitle)
	}
	return p, nil
}

// peopleCall calls one of the People server's tools, whose answer is a
// sentence, the result as JSON, then a correlation ID.
func peopleCall(ctx context.Context, name, tool, sel string, into any) error {
	text, failed, err := callPeople(ctx, name, tool, map[string]any{"select": sel})
	if err != nil {
		return err
	}
	i := strings.Index(text, "{")
	if failed || i < 0 {
		return &peopleError{tool, text}
	}
	if err := json.NewDecoder(strings.NewReader(text[i:])).Decode(into); err != nil {
		return &peopleError{tool, "the answer isn't JSON"}
	}
	return nil
}

type peopleError struct{ tool, text string }

func (e *peopleError) Error() string {
	return e.tool + ": " + strings.Join(strings.Fields(e.text), " ")
}

// field keeps a value to one line of plain text: it goes into the agent's
// context, where brackets could pass for a block of KWA's own.
func field(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case r < 0x20 || r == 0x7f:
			return ' '
		case r == '[' || r == ']':
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > msMaxField {
		s = string(r[:msMaxField])
	}
	return s
}

// startMicrosoftProfile reads the profile soon after start, then checks every
// few minutes whether it's due.
func startMicrosoftProfile() {
	go func() {
		time.Sleep(30 * time.Second)
		for {
			refreshMicrosoftProfile()
			time.Sleep(msCheckEvery)
		}
	}()
}
