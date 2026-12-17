// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package scheduledtasks

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/db"
)

func runsBetween(t *testing.T, from, to string) (int, []db.TaskRun) {
	t.Helper()
	mux := http.NewServeMux()
	(&Handlers{}).RegisterRoutes(mux)
	w := httptest.NewRecorder()
	q := url.Values{"from": {from}, "to": {to}}
	mux.ServeHTTP(w, httptest.NewRequest("GET", "/api/scheduled-tasks/runs?"+q.Encode(), nil))
	var out struct{ Runs []db.TaskRun }
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out.Runs
}

// A day's runs are those that started that day, or stood in for one of its
// occurrences, by the browser's day rather than the workspace's.
func TestRunsBetweenListsADaysRuns(t *testing.T) {
	setupTasksDB(t)
	zone := time.FixedZone("UTC+2", 2*3600)
	day := time.Date(2026, 11, 23, 0, 0, 0, 0, zone)
	mkTask(t, "brief", "daily", day, day, true)
	run := func(id string, scheduledFor, started time.Time) {
		if err := db.CreateTaskRun(db.TaskRun{ID: id, TaskID: "brief", Trigger: "scheduled", Status: "succeeded",
			ScheduledFor: scheduledFor.Format(time.RFC3339)}); err != nil {
			t.Fatal(err)
		}
		db.DB.Exec(`UPDATE task_runs SET created_at = ? WHERE id = ?`, started.UTC().Format("2006-01-02 15:04:05"), id)
	}
	// 23:30 the day before, local: 21:30 UTC, which is the same UTC day.
	run("yesterday", day.Add(-30*time.Minute), day.Add(-30*time.Minute))
	run("morning", day.Add(7*time.Hour+30*time.Minute), day.Add(7*time.Hour+30*time.Minute))
	// Yesterday's evening run, caught up this morning.
	run("caught-up", day.Add(-2*time.Hour), day.Add(8*time.Hour))
	run("tomorrow", day.Add(24*time.Hour), day.Add(24*time.Hour+time.Minute))

	code, runs := runsBetween(t, day.Format(time.RFC3339), day.Add(24*time.Hour).Format(time.RFC3339))
	if code != http.StatusOK {
		t.Fatalf("status %d", code)
	}
	var ids []string
	for _, r := range runs {
		ids = append(ids, r.ID)
	}
	if len(ids) != 2 || ids[0] != "morning" || ids[1] != "caught-up" {
		t.Errorf("runs: %v", ids)
	}

	for _, w := range [][2]string{
		{"", ""},
		{day.Format(time.RFC3339), day.Format(time.RFC3339)},
		{day.Format(time.RFC3339), day.Add(72 * time.Hour).Format(time.RFC3339)},
	} {
		if code, _ := runsBetween(t, w[0], w[1]); code != http.StatusBadRequest {
			t.Errorf("from %q to %q: status %d", w[0], w[1], code)
		}
	}
}
