// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

// Package workspaceupdate tells the owner when the platform has a newer image
// for their workspace, and where to update it.
//
// The platform says so itself: when a new version of the workspace's image is
// ready, it sends the workspace's owner a notification, which the console's
// bell shows. Knowledge Worker Agent reads the owner's unseen notifications
// through the sidecar, with the token of the owner's own request, so it checks
// only while the owner has the app open, and it never marks one read.
//
// The platform keeps a notification until it's read, also after the update.
// An update replaces the image, and with it this server, so a notification
// older than the first start of the version running now has been dealt with.
// One the owner dismisses stays hidden.
package workspaceupdate

import (
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/env"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/layout"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/workspaceapps"
)

// newImage is the platform's notification that a new version of the
// workspace's image is ready.
const newImage = "NEW_IMAGE_VERSION_AVAILABLE"

// maxDismissed bounds the dismissed list: one entry per image version.
const maxDismissed = 50

// state is kept in .system/workspace-update.json.
type state struct {
	// Version is this server's version, and Since when it first ran here.
	Version string    `json:"version"`
	Since   time.Time `json:"since"`
	// Dismissed lists the notifications the owner dismissed, newest last.
	Dismissed []uint64 `json:"dismissed,omitempty"`
}

// Stand-ins that tests replace.
var (
	unseen = workspaceapps.UnseenNotifications
	now    = time.Now
)

var (
	mu      sync.Mutex
	current state
	running string
)

// Off reports whether the administrator turned the notice off.
func Off() bool {
	switch strings.ToLower(strings.TrimSpace(env.Get("KWA_UPDATE_NOTICE"))) {
	case "0", "false", "no", "off":
		return true
	}
	return false
}

func statePath() string { return filepath.Join(layout.System(), "workspace-update.json") }

// Start records the version running now, and since when, if it's new here.
func Start(version string) {
	mu.Lock()
	defer mu.Unlock()
	running = version
	current = state{}
	if b, err := os.ReadFile(statePath()); err == nil {
		_ = json.Unmarshal(b, &current)
	}
	if current.Version == version && !current.Since.IsZero() {
		return
	}
	current.Version, current.Since = version, now().UTC()
	if err := save(current); err != nil {
		log.Printf("[workspace-update] couldn't save the version's start: %v", err)
	}
}

func save(s state) error {
	if err := os.MkdirAll(filepath.Dir(statePath()), 0o700); err != nil {
		return err
	}
	b, _ := json.MarshalIndent(s, "", "  ")
	tmp := statePath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, statePath())
}

// Status is the answer of GET /api/workspace/update.
type Status struct {
	Available bool `json:"available"`
	// Why there's nothing to show, when that isn't simply no update:
	// "off", "not-in-workspace", "no-token" or "unavailable".
	Reason string `json:"reason,omitempty"`
	// The notification, to dismiss it by.
	ID string `json:"id,omitempty"`
	// The image version the platform has ready, and since when.
	Tag string     `json:"tag,omitempty"`
	At  *time.Time `json:"at,omitempty"`
	// The console page whose workspace card offers Update.
	ConsoleURL string `json:"console_url,omitempty"`
}

// HandleStatus (GET /api/workspace/update) says whether an update is waiting.
// It reads the owner's notifications with the request's token and changes
// nothing.
func HandleStatus(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, status(r))
}

func status(r *http.Request) Status {
	if Off() {
		return Status{Reason: "off"}
	}
	ws, err := strconv.ParseUint(strings.TrimSpace(os.Getenv("STRONG_NETWORK_WORKSPACE_ID")), 10, 64)
	if err != nil || ws == 0 {
		return Status{Reason: "not-in-workspace"}
	}
	token := workspaceapps.OwnerToken(r)
	if token == "" {
		return Status{Reason: "no-token"}
	}
	list, err := unseen(r.Context(), token)
	if err != nil {
		// The sidecar's message can carry details from the platform: only its codes are logged.
		var se *workspaceapps.Error
		if errors.As(err, &se) {
			log.Printf("[workspace-update] notifications: HTTP %d, grpc code %d", se.Status, se.Code)
		} else {
			log.Printf("[workspace-update] notifications: %v", err)
		}
		return Status{Reason: "unavailable"}
	}
	n, ok := waiting(list, ws)
	if !ok {
		return Status{}
	}
	at := n.Time.UTC()
	return Status{
		Available:  true,
		ID:         strconv.FormatUint(n.ID, 10),
		Tag:        n.Resource,
		At:         &at,
		ConsoleURL: consoleURL(os.Getenv("STRONG_NETWORK_DOMAIN"), n.ProjectID),
	}
}

// waiting returns the newest new-image notification for workspace ws that
// hasn't been dealt with: none from before the version running now first ran,
// none for that version, and none the owner dismissed.
func waiting(list []workspaceapps.Notification, ws uint64) (workspaceapps.Notification, bool) {
	mu.Lock()
	since, version, dismissed := current.Since, running, slices.Clone(current.Dismissed)
	mu.Unlock()
	var best workspaceapps.Notification
	found := false
	for _, n := range list {
		if n.Type != newImage || n.WorkspaceID != ws || !n.Time.After(since) ||
			(version != "" && n.Resource == version) || slices.Contains(dismissed, n.ID) {
			continue
		}
		if !found || n.Time.After(best.Time) {
			best, found = n, true
		}
	}
	return best, found
}

var hostRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+(:[0-9]{1,5})?$`)

// consoleURL is the project's home page in the console, where the workspace's
// card offers Update; without a project, the console's start page, which
// opens the owner's current project. "" when the domain isn't a host name.
func consoleURL(domain string, project uint64) string {
	domain = strings.ToLower(strings.TrimSpace(domain))
	if !hostRe.MatchString(domain) {
		return ""
	}
	if project == 0 {
		return "https://" + domain + "/"
	}
	return "https://" + domain + "/project/" + strconv.FormatUint(project, 10)
}

// HandleDismiss (POST /api/workspace/update/dismiss, {"id": "…"}) hides one
// notification for good. It stays unread in the console.
func HandleDismiss(w http.ResponseWriter, r *http.Request) {
	var body struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "Invalid JSON body"})
		return
	}
	id, err := strconv.ParseUint(body.ID, 10, 64)
	if err != nil || id == 0 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "id is required"})
		return
	}
	mu.Lock()
	defer mu.Unlock()
	if !slices.Contains(current.Dismissed, id) {
		next := current
		next.Dismissed = append(slices.Clone(current.Dismissed), id)
		if over := len(next.Dismissed) - maxDismissed; over > 0 {
			next.Dismissed = next.Dismissed[over:]
		}
		if err := save(next); err != nil {
			log.Printf("[workspace-update] couldn't save a dismissal: %v", err)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Couldn't save that. Try again."})
			return
		}
		current = next
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
