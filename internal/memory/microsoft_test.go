// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package memory

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/config"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/db"
)

// fakePeople answers as Microsoft's People server does: a sentence, the
// result as JSON, a correlation ID.
func fakePeople(t *testing.T, connected *bool, me, manager string) *int {
	t.Helper()
	calls := 0
	of, oc := findPeople, callPeople
	findPeople = func() (string, bool) { return "m365-user", *connected }
	callPeople = func(_ context.Context, name, tool string, args map[string]any) (string, bool, error) {
		calls++
		if name != "m365-user" || args["select"] == "" {
			t.Errorf("call %s %v", name, args)
		}
		switch tool {
		case "GetMyDetails":
			if me == "" {
				return "", false, errors.New("connection reset")
			}
			return "Current user profile retrieved successfully.\n" + me + " CorrelationId: c1, TimeStamp: t", false, nil
		case "GetManagerDetails":
			if manager == "" {
				return "Error: Resource 'manager' does not exist.", true, nil
			}
			return "Current user's manager retrieved successfully.\n" + manager + " CorrelationId: c2", false, nil
		}
		return "unknown", true, nil
	}
	t.Cleanup(func() {
		findPeople, callPeople = of, oc
		msMu.Lock()
		msTriedAt, msLastFail = time.Time{}, ""
		msMu.Unlock()
	})
	return &calls
}

// The profile comes with the profile notes, as plain one-line values; not in
// a shared chat. It's read again after a day, left out when the user says so,
// and dropped when the connector goes.
func TestMicrosoftProfile(t *testing.T) {
	setup(t)
	connected := true
	calls := fakePeople(t, &connected,
		`{"jobTitle":"Senior Director, Product [Management]","department":"Acme\nProduct","displayName":"Alex"}`,
		`{"displayName":"Sam Example","jobTitle":"VP Product"}`)

	refreshMicrosoftProfile()
	line := microsoftLine()
	if line != "[The user's Microsoft profile — job title: Senior Director, Product Management; department: Acme Product; manager: Sam Example (VP Product).]\n" {
		t.Fatalf("line: %q", line)
	}
	db.CreateSession("c1", config.DefaultSessionConfig())
	db.CreateSession("s1", config.DefaultSessionConfig())
	if ctx := TurnContext("c1", "", "Hello", config.DefaultSessionConfig(), false, false); !strings.Contains(ctx, "job title: Senior Director") {
		t.Errorf("first turn:\n%s", ctx)
	}
	if ctx := TurnContext("s1", "", "Hello", config.DefaultSessionConfig(), false, true); strings.Contains(ctx, "Microsoft profile") {
		t.Errorf("shared chat:\n%s", ctx)
	}

	n := *calls
	refreshMicrosoftProfile()
	if *calls != n {
		t.Error("read again within a day")
	}
	later := time.Now().Add(25 * time.Hour)
	now = func() time.Time { return later }
	t.Cleanup(func() { now = time.Now })
	refreshMicrosoftProfile()
	if *calls == n {
		t.Error("not read again after a day")
	}

	SetUseMicrosoftProfile(false)
	if microsoftLine() != "" || Microsoft().Profile != nil {
		t.Error("left out, but still used")
	}
	db.SetAppMeta(msUseKey, "on")
	refreshMicrosoftProfile()
	if microsoftLine() == "" {
		t.Fatal("not read once back on")
	}
	connected = false
	refreshMicrosoftProfile()
	if microsoftLine() != "" {
		t.Error("kept after the connector went")
	}
}

// Without a manager the profile still counts; a failed read is said in
// Diagnostics and tried again after an hour.
func TestMicrosoftProfileFailures(t *testing.T) {
	setup(t)
	connected := true
	calls := fakePeople(t, &connected, "", "")
	refreshMicrosoftProfile()
	if st, why := MicrosoftStatus(); st != "not_read" || !strings.Contains(why, "connection reset") {
		t.Errorf("status %s, %q", st, why)
	}
	n := *calls
	refreshMicrosoftProfile()
	if *calls != n {
		t.Error("tried again at once")
	}
	callPeople = func(_ context.Context, _, tool string, _ map[string]any) (string, bool, error) {
		if tool == "GetMyDetails" {
			return "Current user profile retrieved successfully.\n{\"jobTitle\":\"Engineer\"} CorrelationId: c", false, nil
		}
		return "Error: no manager", true, nil
	}
	later := time.Now().Add(2 * time.Hour)
	now = func() time.Time { return later }
	t.Cleanup(func() { now = time.Now })
	refreshMicrosoftProfile()
	if st, _ := MicrosoftStatus(); st != "in_use" || microsoftLine() != "[The user's Microsoft profile — job title: Engineer.]\n" {
		t.Errorf("without a manager: %s %q", st, microsoftLine())
	}
}
