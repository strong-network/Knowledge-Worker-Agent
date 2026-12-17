// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package reminders

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/db"
)

// maxBody bounds a request.
const maxBody = 64 << 10

// RegisterRoutes adds the reminder routes. The recall server uses the list,
// add and update ones; the page uses them all.
func RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/reminders", handleList)
	mux.HandleFunc("POST /api/reminders", handleAdd)
	mux.HandleFunc("POST /api/reminders/{id}/update", handleUpdate)
	mux.HandleFunc("POST /api/reminders/{id}/notified", handleNotified)
	mux.HandleFunc("GET /api/reminders/outlook", handleGetOutlook)
	mux.HandleFunc("PUT /api/reminders/outlook", handleSetOutlook)
	mux.HandleFunc("POST /api/reminders/{id}/outlook", handleOutlook)
	mux.HandleFunc("GET /api/time-zone", handleGetZone)
	mux.HandleFunc("PUT /api/time-zone", handleSetZone)
}

// handleList serves GET /api/reminders: the open reminders, or with
// session_id a chat's in any state. brief=1, here and on the changes, is the
// agent's shorter shape.
func handleList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	at := now()
	var list []View
	if sid := q.Get("session_id"); sid != "" {
		list = []View{}
		for _, rem := range db.ListChatReminders(sid) {
			list = append(list, view(rem, at))
		}
	} else {
		list = Open()
	}
	if q.Get("brief") == "1" {
		out := make([]brief, 0, len(list))
		for _, v := range list {
			out = append(out, briefOf(v))
		}
		loc := Zone()
		writeJSON(w, http.StatusOK, map[string]any{"reminders": out, "now": say(at.In(loc))})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"reminders": list,
		// Some were added, ever: Today's examples go once one was.
		"used": db.AnyReminders(),
		// The recall server is on, so the agent can add them.
		"tools":     RecallOn(),
		"time_zone": zoneName(Zone()),
	})
}

func handleAdd(w http.ResponseWriter, r *http.Request) {
	var req AddRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "The request isn't valid JSON.")
		return
	}
	v, err := Add(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	var rem any = v
	if r.URL.Query().Get("brief") == "1" {
		rem = briefOf(v)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"reminder": rem,
		"message":  "Reminder set for " + v.When + ": " + v.Text + ". Tell the user, with the time.",
	})
}

func handleUpdate(w http.ResponseWriter, r *http.Request) {
	var req UpdateRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "The request isn't valid JSON.")
		return
	}
	v, err := Update(r.PathValue("id"), req)
	if errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusNotFound, "There's no reminder with that id; list them with reminder_list.")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	if r.URL.Query().Get("brief") == "1" {
		writeJSON(w, http.StatusOK, map[string]any{"reminder": briefOf(v)})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"reminder": v})
}

// handleGetOutlook serves GET /api/reminders/outlook: whether reminders can
// go to Outlook now, and the setting.
func handleGetOutlook(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, Outlook())
}

// handleSetOutlook serves PUT /api/reminders/outlook: {"setting": "always" |
// "ask" | "never"}.
func handleSetOutlook(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Setting string `json:"setting"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "The request isn't valid JSON.")
		return
	}
	if err := SetOutlookSetting(req.Setting); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, Outlook())
}

// handleOutlook serves POST /api/reminders/{id}/outlook: the user's answer
// for one reminder, {"add": true|false}, with the setting when the answer
// sets it too. Adding answers once the event is made, or with why not.
func handleOutlook(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Add     bool   `json:"add"`
		Setting string `json:"setting"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "The request isn't valid JSON.")
		return
	}
	v, err := SetOutlook(r.PathValue("id"), req.Add, req.Setting)
	switch {
	case errors.Is(err, ErrNotFound):
		writeError(w, http.StatusNotFound, "There's no such reminder.")
	case errors.Is(err, ErrNoCalendar):
		writeError(w, http.StatusConflict, "Outlook Calendar isn't connected. Turn it on in Connectors, then try again.")
	case err != nil:
		writeError(w, http.StatusBadRequest, err.Error())
	default:
		writeJSON(w, http.StatusOK, map[string]any{"reminder": v, "outlook": Outlook()})
	}
}

// handleNotified serves POST /api/reminders/{id}/notified: claims a due
// reminder's one notification. Only the window that gets claimed: true shows
// it.
func handleNotified(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"claimed": db.ClaimReminderNotice(r.PathValue("id"))})
}

func handleGetZone(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"time_zone": zoneName(Zone()), "now": now().In(Zone()).Format(time.RFC3339)})
}

// handleSetZone serves PUT /api/time-zone {"time_zone": "Europe/Zurich"}: the
// browser's zone, saved when the app loads.
func handleSetZone(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TimeZone string `json:"time_zone"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "The request isn't valid JSON.")
		return
	}
	if err := SetZone(req.TimeZone); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"time_zone": req.TimeZone})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}
