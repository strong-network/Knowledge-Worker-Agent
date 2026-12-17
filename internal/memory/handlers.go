// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package memory

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/chat"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/db"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/opencodev2"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/reminders"
)

const maxBody = 64 << 10

// RegisterRoutes adds the memory routes. The recall server uses search,
// remember (POST /api/memory) and forget; the page the rest.
func RegisterRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/memory/search", handleSearch)
	mux.HandleFunc("POST /api/memory", handleRemember)
	mux.HandleFunc("POST /api/memory/{ref}/forget", handleForget)

	mux.HandleFunc("GET /api/memory", handleList)
	mux.HandleFunc("POST /api/memory/entries", handleAdd)
	mux.HandleFunc("PUT /api/memory/entries/{id}", handleEdit)
	mux.HandleFunc("POST /api/memory/entries/{id}/delete", handleDelete)
	mux.HandleFunc("POST /api/memory/entries/{id}/restore", handleRestore)
	mux.HandleFunc("POST /api/memory/entries/{id}/accept", handleAccept)
	mux.HandleFunc("POST /api/memory/entries/{id}/dismiss", handleDismiss)
	mux.HandleFunc("GET /api/memory/history", handleHistory)
	mux.HandleFunc("POST /api/memory/history/{id}/undo", handleUndo)
	mux.HandleFunc("GET /api/memory/chats/{session_id}", handleChat)
	mux.HandleFunc("PUT /api/memory/settings", handleSettings)
	mux.HandleFunc("PUT /api/memory/microsoft", handleMicrosoft)
	mux.HandleFunc("GET /api/memory/learn", handleLearning)
	mux.HandleFunc("POST /api/memory/learn", handleLearn)
	mux.HandleFunc("GET /api/memory/export", handleExport)
	mux.HandleFunc("POST /api/memory/forget-all", handleForgetAll)
}

// brief is a note as the agent sees it, small for its context.
type brief struct {
	ID       string `json:"id"`
	Kind     string `json:"kind"`
	Text     string `json:"text"`
	From     string `json:"from"`
	Internal bool   `json:"internal,omitempty"`
}

func briefOf(e db.MemoryEntry) brief {
	return brief{ID: Ref(e.ID), Kind: e.Kind, Text: e.Text, From: describe(e), Internal: e.Internal}
}

// handleSearch serves GET /api/memory/search?q=&session_id=: the agent's
// memory_search, with brief=1.
func handleSearch(w http.ResponseWriter, r *http.Request) {
	if !On() {
		writeError(w, http.StatusConflict, "Memory is off.")
		return
	}
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 || limit > 20 {
		limit = 8
	}
	project := ""
	if dir := q.Get("dir"); dir != "" {
		if sid, _ := chat.TurnIn(dir); sid != "" {
			_, project = db.SessionTitleAndProject(sid)
		}
	}
	found := Search(q.Get("q"), project, limit)
	out := make([]brief, 0, len(found))
	for _, e := range found {
		out = append(out, briefOf(e))
	}
	writeJSON(w, http.StatusOK, map[string]any{"notes": out})
}

func handleRemember(w http.ResponseWriter, r *http.Request) {
	var req RememberRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "The request isn't valid JSON.")
		return
	}
	e, err := Remember(req)
	if err != nil {
		writeError(w, http.StatusBadRequest, sentence(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"note": briefOf(e), "message": "Kept as " + Ref(e.ID) + ". Tell the user, briefly."})
}

func handleForget(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Dir string `json:"dir"`
	}
	json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&req)
	e, err := Forget(r.PathValue("ref"), req.Dir)
	if errors.Is(err, ErrNotFound) {
		writeError(w, http.StatusNotFound, "There's no note with that id; find it with memory_search.")
		return
	}
	if err != nil {
		writeError(w, http.StatusInternalServerError, sentence(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"forgot": briefOf(e)})
}

// handleList serves GET /api/memory: the notes, and whether memory is on.
func handleList(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"notes": Notes(),
		// The administrator left memory on (KWA_MEMORY).
		"available": Available(),
		// The user's switch, Let KWA remember things.
		"on": On(),
		// The recall server is on, so the agent can keep notes.
		"tools": reminders.RecallOn(),
		// The user's Microsoft profile, and its switch.
		"microsoft": Microsoft(),
		// Learning from past chats.
		"learn": Learning(),
	})
}

type entryRequest struct {
	Kind     *string `json:"kind"`
	Scope    *string `json:"scope"`
	Text     *string `json:"text"`
	Triggers *string `json:"triggers"`
	Internal *bool   `json:"internal"`
}

func str(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func handleAdd(w http.ResponseWriter, r *http.Request) {
	var req entryRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&req); err != nil || req.Kind == nil || req.Text == nil {
		writeError(w, http.StatusBadRequest, "Give the note's kind and text.")
		return
	}
	e, err := AddNote(*req.Kind, str(req.Scope), *req.Text, str(req.Triggers), req.Internal != nil && *req.Internal)
	if err != nil {
		writeError(w, http.StatusBadRequest, sentence(err))
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"note": e})
}

func pathID(r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	return id, err == nil
}

func handleEdit(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	var req entryRequest
	if !ok || json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&req) != nil {
		writeError(w, http.StatusBadRequest, "The request isn't valid.")
		return
	}
	e, err := Edit(id, NoteChange{Kind: req.Kind, Scope: req.Scope, Text: req.Text, Triggers: req.Triggers, Internal: req.Internal})
	writeEntry(w, e, err)
}

func handleDelete(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "The request isn't valid.")
		return
	}
	e, err := Delete(id)
	writeEntry(w, e, err)
}

func handleRestore(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "The request isn't valid.")
		return
	}
	e, err := Restore(id)
	writeEntry(w, e, err)
}

func handleAccept(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "The request isn't valid.")
		return
	}
	e, err := Accept(id)
	writeEntry(w, e, err)
}

func handleDismiss(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "The request isn't valid.")
		return
	}
	e, err := Dismiss(id)
	writeEntry(w, e, err)
}

// handleHistory serves GET /api/memory/history: the changes memory made on
// its own in the last 30 days.
func handleHistory(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"changes": History()})
}

func handleUndo(w http.ResponseWriter, r *http.Request) {
	id, ok := pathID(r)
	if !ok {
		writeError(w, http.StatusBadRequest, "The request isn't valid.")
		return
	}
	if err := Undo(id); err != nil {
		writeError(w, http.StatusNotFound, "That change can't be undone any more.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func writeEntry(w http.ResponseWriter, e db.MemoryEntry, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		writeError(w, http.StatusNotFound, "That note isn't there any more.")
	case err != nil:
		writeError(w, http.StatusBadRequest, sentence(err))
	default:
		writeJSON(w, http.StatusOK, map[string]any{"note": e})
	}
}

// handleChat serves GET /api/memory/chats/{session_id}: the notes kept in a
// chat, for its rows; how many notes and reminders it has had, for the share
// dialog; and how many notes were learned there, for the delete confirmation.
func handleChat(w http.ResponseWriter, r *http.Request) {
	sid := r.PathValue("session_id")
	writeJSON(w, http.StatusOK, map[string]any{"notes": db.ListChatMemory(sid), "used": UsedCount(sid), "learned": LearnedIn(sid)})
}

func handleSettings(w http.ResponseWriter, r *http.Request) {
	var req struct {
		On *bool `json:"on"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&req); err != nil || req.On == nil {
		writeError(w, http.StatusBadRequest, "Say whether memory is on.")
		return
	}
	if err := SetOn(*req.On); err != nil {
		writeError(w, http.StatusInternalServerError, "Couldn't save the setting.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"on": On()})
}

// handleMicrosoft serves PUT /api/memory/microsoft: {"use": true|false}, the
// switch for the user's Microsoft profile.
func handleMicrosoft(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Use *bool `json:"use"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody)).Decode(&req); err != nil || req.Use == nil {
		writeError(w, http.StatusBadRequest, "Say whether to use the Microsoft profile.")
		return
	}
	if err := SetUseMicrosoftProfile(*req.Use); err != nil {
		writeError(w, http.StatusInternalServerError, "Couldn't save the setting.")
		return
	}
	writeJSON(w, http.StatusOK, Microsoft())
}

// handleLearning serves GET /api/memory/learn: how learning from past chats
// is going.
func handleLearning(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, Learning())
}

// handleLearn serves POST /api/memory/learn: starts learning from past chats.
func handleLearn(w http.ResponseWriter, r *http.Request) {
	if err := StartLearning(); err != nil {
		writeError(w, http.StatusConflict, sentence(err))
		return
	}
	writeJSON(w, http.StatusOK, Learning())
}

func handleExport(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/markdown; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="my-memory.md"`)
	w.Write([]byte(Export()))
}

func handleForgetAll(w http.ResponseWriter, r *http.Request) {
	if err := ForgetAll(); err != nil {
		writeError(w, http.StatusInternalServerError, "Couldn't forget everything. Try again.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// sentence makes an error read as a sentence.
func sentence(err error) string {
	s := err.Error()
	if s == "" {
		return s
	}
	s = strings.ToUpper(s[:1]) + s[1:]
	if !strings.HasSuffix(s, ".") {
		s += "."
	}
	return s
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]any{"error": msg})
}

// memoryTools matches the recall server's memory tools.
const memoryTools = "recall_memory_*"

// Setup hides the memory tools while memory is off, with the permission
// rules and tool.use policies of opencode's configuration, after the
// connectors' Access settings; a change of the user's switch reloads opencode.
// Call it after the connector settings set theirs.
func Setup() {
	prev := opencodev2.ConnectorRules
	opencodev2.ConnectorRules = func() (map[string]string, []map[string]any) {
		perm := map[string]string{}
		var policies []map[string]any
		if prev != nil {
			p, pol := prev()
			for k, v := range p {
				perm[k] = v
			}
			policies = pol
		}
		if !On() {
			perm[memoryTools] = "deny"
			policies = append(policies, map[string]any{"action": "tool.use", "resource": memoryTools + ":*", "effect": "deny"})
		}
		return perm, policies
	}
	onChange = func() { go chat.ReloadServerAgents() }
}
