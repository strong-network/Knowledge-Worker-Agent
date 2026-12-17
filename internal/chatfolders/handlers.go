// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

// Package chatfolders serves the folders of the chat list: the user's own
// folders (create, rename, recolor, delete) and moving a chat between them,
// Starred and Recent. A chat is in one folder at a time.
package chatfolders

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/chat"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/db"
)

// MaxNameLength is the longest folder name, in characters.
const MaxNameLength = 40

// Colors are the folder colors, by name: the browser has a shade of each for
// the light and the dark theme. None is orange or blue, which the chat list
// uses for a chat's state.
var Colors = []string{"teal", "purple", "magenta", "brown", "slate", "grey"}

// reserved are the chat list's own groups.
var reserved = []string{"Starred", "Recent", "Temporary"}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

// cleanName trims a folder name and says what's wrong with it, if anything.
func cleanName(raw string) (string, string) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", "Enter a folder name."
	}
	if utf8.RuneCountInString(name) > MaxNameLength {
		return "", "Use 40 characters or fewer."
	}
	if strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return "", "Use letters, numbers, spaces and punctuation."
	}
	for _, r := range reserved {
		if strings.EqualFold(name, r) {
			return "", r + " is already a group in the chat list. Choose another name."
		}
	}
	return name, ""
}

func validColor(c string) bool {
	for _, v := range Colors {
		if c == v {
			return true
		}
	}
	return false
}

const nameTaken = "A folder with this name already exists."

// HandleList serves GET /api/folders.
func HandleList(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"folders": db.ListFolders()})
}

// HandleCreate serves POST /api/folders with {"name", "color"}.
func HandleCreate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name  string `json:"name"`
		Color string `json:"color"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil {
		writeError(w, http.StatusBadRequest, "The request body wasn't valid.")
		return
	}
	name, problem := cleanName(body.Name)
	if problem != "" {
		writeError(w, http.StatusBadRequest, problem)
		return
	}
	if !validColor(body.Color) {
		writeError(w, http.StatusBadRequest, "Choose one of the folder colors.")
		return
	}
	f, err := db.CreateFolder(chat.NewUUID(), name, body.Color)
	switch {
	case errors.Is(err, db.ErrFolderNameTaken):
		writeError(w, http.StatusConflict, nameTaken)
	case err != nil:
		writeError(w, http.StatusInternalServerError, "The folder couldn't be saved.")
	default:
		writeJSON(w, http.StatusCreated, f)
	}
}

// HandleUpdate serves PATCH /api/folders/{id} with {"name"} or {"color"}, or both.
func HandleUpdate(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Name  *string `json:"name"`
		Color *string `json:"color"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096)).Decode(&body); err != nil || (body.Name == nil && body.Color == nil) {
		writeError(w, http.StatusBadRequest, `Send {"name"} or {"color"}.`)
		return
	}
	var name, color string
	if body.Name != nil {
		var problem string
		if name, problem = cleanName(*body.Name); problem != "" {
			writeError(w, http.StatusBadRequest, problem)
			return
		}
	}
	if body.Color != nil {
		if color = *body.Color; !validColor(color) {
			writeError(w, http.StatusBadRequest, "Choose one of the folder colors.")
			return
		}
	}
	f, err := db.UpdateFolder(r.PathValue("id"), name, color)
	switch {
	case errors.Is(err, db.ErrFolderNotFound):
		writeError(w, http.StatusNotFound, "This folder no longer exists.")
	case errors.Is(err, db.ErrFolderNameTaken):
		writeError(w, http.StatusConflict, nameTaken)
	case err != nil:
		writeError(w, http.StatusInternalServerError, "The folder couldn't be saved.")
	default:
		writeJSON(w, http.StatusOK, f)
	}
}

// HandleDelete serves DELETE /api/folders/{id}. The folder's chats move to
// Recent; none is deleted.
func HandleDelete(w http.ResponseWriter, r *http.Request) {
	moved, err := db.DeleteFolder(r.PathValue("id"))
	switch {
	case errors.Is(err, db.ErrFolderNotFound):
		writeError(w, http.StatusNotFound, "This folder no longer exists.")
	case err != nil:
		writeError(w, http.StatusInternalServerError, "The folder couldn't be deleted.")
	default:
		writeJSON(w, http.StatusOK, map[string]any{"moved": moved})
	}
}

// HandleMove serves PUT /api/sessions/{session_id}/folder with {"folder"}:
// "starred", a folder's ID, or "" for Recent.
func HandleMove(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Folder *string `json:"folder"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body); err != nil || body.Folder == nil {
		writeError(w, http.StatusBadRequest, `Send {"folder": "starred"}, a folder ID, or "" for Recent.`)
		return
	}
	err := db.MoveChat(r.PathValue("session_id"), *body.Folder)
	switch {
	case errors.Is(err, db.ErrChatNotFound):
		writeError(w, http.StatusNotFound, "This chat no longer exists.")
	case errors.Is(err, db.ErrFolderNotFound):
		writeError(w, http.StatusNotFound, "This folder no longer exists.")
	case errors.Is(err, db.ErrChatTemporary):
		writeError(w, http.StatusConflict, "Temporary chats can't be moved. Keep the chat first.")
	case err != nil:
		writeError(w, http.StatusInternalServerError, "The chat couldn't be moved.")
	default:
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	}
}
