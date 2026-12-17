// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package entra

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/layout"
)

// SignIn is one Microsoft sign-in, which only Knowledge Worker Agent keeps:
// opencode gets the access tokens, never the refresh token. A refresh token is
// for the user and the app, not for one API, so every connector that signs in
// with the same app shares it, and each gets an access token of its own.
type SignIn struct {
	ClientID     string `json:"clientId"`
	Tenant       string `json:"tenant"`
	Account      string `json:"account,omitempty"`
	RefreshToken string `json:"refreshToken"`
	// Failed says why Microsoft refused the refresh token: every connector of
	// the sign-in needs the user to sign in again.
	Failed     string                `json:"failed,omitempty"`
	Connectors map[string]*Connector `json:"connectors"`
}

// Connector is one connector's part of a sign-in.
type Connector struct {
	ServerURL   string    `json:"serverUrl"`
	Scopes      []string  `json:"scopes"`
	AccessToken string    `json:"accessToken,omitempty"`
	ExpiresAt   time.Time `json:"expiresAt"`
	// Failed says why Microsoft refused a token for this connector's API alone,
	// such as one an administrator hasn't approved yet. It's tried again after
	// retryFailed, and at the next sign-in.
	Failed   string    `json:"failed,omitempty"`
	FailedAt time.Time `json:"failedAt,omitempty"`
	// Unanswered is a Failed that came from Microsoft not answering rather
	// than refusing, so it's tried again at the next tick.
	Unanswered bool `json:"unanswered,omitempty"`
}

func (s *SignIn) app() App { return App{ClientID: s.ClientID, Tenant: s.Tenant} }

var (
	storeMu  sync.Mutex
	serverRe = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,127}$`)
)

func storeDir() string { return filepath.Join(layout.System(), "entra") }
func appsDir() string  { return filepath.Join(storeDir(), "apps") }

func serverKey(server string) (string, error) {
	name := strings.ToLower(strings.TrimSpace(server))
	if !serverRe.MatchString(name) || strings.Contains(name, "..") {
		return "", fmt.Errorf("connector name %q can't name a file", server)
	}
	return name, nil
}

func signInPath(app App) (string, error) {
	a, ok := NewApp(app.ClientID, app.Tenant)
	if !ok || strings.Contains(a.Tenant, "..") {
		return "", fmt.Errorf("app %q in %q can't name a file", app.ClientID, app.Tenant)
	}
	return filepath.Join(appsDir(), strings.ToLower(a.ClientID+"_"+a.Tenant)+".json"), nil
}

func loadLocked(app App) (*SignIn, error) {
	p, err := signInPath(app)
	if err != nil {
		return nil, err
	}
	return readSignIn(p)
}

func readSignIn(p string) (*SignIn, error) {
	b, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var s SignIn
	if err := json.Unmarshal(b, &s); err != nil {
		return nil, fmt.Errorf("read %s: %w", p, err)
	}
	if s.Connectors == nil {
		s.Connectors = map[string]*Connector{}
	}
	return &s, nil
}

func saveLocked(s *SignIn) error {
	p, err := signInPath(s.app())
	if err != nil {
		return err
	}
	return writePrivate(p, s)
}

// writePrivate writes v as JSON to p, readable by the user alone, replacing
// the file in one step.
func writePrivate(p string, v any) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(p), ".record-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(b); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), p)
}

func removeLocked(app App) error {
	p, err := signInPath(app)
	if err != nil {
		return err
	}
	if err := os.Remove(p); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return nil
}

// listLocked returns every sign-in, after moving any left in the old place.
func listLocked() ([]*SignIn, error) {
	moveOldLocked()
	entries, err := os.ReadDir(appsDir())
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []*SignIn
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		s, err := readSignIn(filepath.Join(appsDir(), e.Name()))
		if err != nil || s == nil {
			continue
		}
		out = append(out, s)
	}
	return out, nil
}

// findLocked returns the sign-in a connector is part of.
func findLocked(server string) (*SignIn, *Connector, string) {
	key, err := serverKey(server)
	if err != nil {
		return nil, nil, ""
	}
	all, _ := listLocked()
	for _, s := range all {
		if c := s.Connectors[key]; c != nil {
			return s, c, key
		}
	}
	return nil, nil, key
}

// oldRecord is a sign-in as releases before shared sign-ins kept it: one file
// per connector, directly in the entra folder.
type oldRecord struct {
	Server       string    `json:"server"`
	ServerURL    string    `json:"serverUrl"`
	ClientID     string    `json:"clientId"`
	Tenant       string    `json:"tenant"`
	Scopes       []string  `json:"scopes"`
	Account      string    `json:"account,omitempty"`
	AccessToken  string    `json:"accessToken"`
	RefreshToken string    `json:"refreshToken"`
	ExpiresAt    time.Time `json:"expiresAt"`
	Failed       string    `json:"failed,omitempty"`
}

var failedCodeRe = regexp.MustCompile(`\(AADSTS(\d+)\)\s*$`)

// moveOldLocked turns each connector's sign-in kept in the old place into its
// app's sign-in, so nobody signs in again, and deletes the old file once the
// new one is written. Of two old sign-ins with the same app, the newer refresh
// token is kept. A refusal for an API that wasn't granted is kept as that
// connector's and tried again; any other means signing in again.
func moveOldLocked() {
	entries, err := os.ReadDir(storeDir())
	if err != nil {
		return
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		p := filepath.Join(storeDir(), e.Name())
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		var r oldRecord
		if json.Unmarshal(b, &r) != nil || r.Server == "" || r.RefreshToken == "" {
			continue
		}
		key, err := serverKey(r.Server)
		if err != nil {
			continue
		}
		app := App{ClientID: r.ClientID, Tenant: r.Tenant}
		s, err := loadLocked(app)
		if err != nil {
			log.Printf("[entra] move the sign-in of %s: %v", r.Server, err)
			continue
		}
		c := &Connector{ServerURL: r.ServerURL, Scopes: r.Scopes, AccessToken: r.AccessToken, ExpiresAt: r.ExpiresAt}
		failedAll := ""
		if r.Failed != "" {
			if m := failedCodeRe.FindStringSubmatch(r.Failed); m != nil && notGranted(atoi(m[1])) {
				c.Failed = r.Failed
			} else {
				failedAll = r.Failed
			}
		}
		if s == nil || newest(s) < r.ExpiresAt.Unix() {
			if s == nil {
				s = &SignIn{ClientID: r.ClientID, Tenant: r.Tenant, Connectors: map[string]*Connector{}}
			}
			s.Account, s.RefreshToken, s.Failed = r.Account, r.RefreshToken, failedAll
		}
		s.Connectors[key] = c
		if err := saveLocked(s); err != nil {
			log.Printf("[entra] move the sign-in of %s: %v", r.Server, err)
			continue
		}
		_ = os.Remove(p)
		log.Printf("[entra] %s: sign-in moved to its app's, shared with the app's other connectors", key)
	}
}

func newest(s *SignIn) int64 {
	var n int64
	for _, c := range s.Connectors {
		n = max(n, c.ExpiresAt.Unix())
	}
	return n
}

func atoi(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// State is what the connector list shows of a connector's Microsoft sign-in.
type State struct {
	Account string
	// Failed says why the connector can't be used until something changes: the
	// whole sign-in's refusal, or this connector's.
	Failed string
	// Shared is how many connectors the sign-in covers, this one included.
	Shared int
}

// Status returns the connector's Microsoft sign-in; ok is false when it has none.
func Status(server string) (State, bool) {
	storeMu.Lock()
	defer storeMu.Unlock()
	s, c, _ := findLocked(server)
	if s == nil {
		return State{}, false
	}
	failed := s.Failed
	if failed == "" {
		failed = c.Failed
	}
	return State{Account: s.Account, Failed: failed, Shared: len(s.Connectors)}, true
}

// AppStatus returns the app's Microsoft sign-in, whichever connectors are in it
// now, even none: a connector turned on joins it without signing in again.
// ok is false when the app has no sign-in.
func AppStatus(app App) (State, bool) {
	storeMu.Lock()
	defer storeMu.Unlock()
	moveOldLocked()
	s, err := loadLocked(app)
	if err != nil || s == nil {
		return State{}, false
	}
	return State{Account: s.Account, Failed: s.Failed, Shared: len(s.Connectors)}, true
}

// Has reports whether Knowledge Worker Agent keeps a Microsoft sign-in for the
// connector called server.
func Has(server string) bool {
	_, ok := Status(server)
	return ok
}

// SignOut removes the Microsoft sign-in the connector is part of, and returns
// every connector it covered, sorted, so the caller can remove opencode's copy
// of each. It returns nothing when the connector has no sign-in.
func SignOut(server string) ([]string, error) {
	// After any renewal in progress has handed its tokens over, so none comes
	// back once the caller has removed them.
	appMu.Lock()
	defer appMu.Unlock()
	storeMu.Lock()
	defer storeMu.Unlock()
	s, _, _ := findLocked(server)
	if s == nil {
		return nil, nil
	}
	if err := removeLocked(s.app()); err != nil {
		return nil, err
	}
	names := make([]string, 0, len(s.Connectors))
	for name := range s.Connectors {
		names = append(names, name)
	}
	sort.Strings(names)
	log.Printf("[entra] signed out of %s", strings.Join(names, ", "))
	return names, nil
}

// Token returns a connector's current access token and address, for Knowledge
// Worker Agent's own calls to it, such as listing its tools. ok is false when
// the connector has no usable token.
func Token(server string) (serverURL, accessToken string, ok bool) {
	storeMu.Lock()
	defer storeMu.Unlock()
	s, c, _ := findLocked(server)
	if s == nil || s.Failed != "" || c.Failed != "" || c.AccessToken == "" || time.Now().After(c.ExpiresAt) {
		return "", "", false
	}
	return c.ServerURL, c.AccessToken, true
}

// Connectors returns every connector a Microsoft sign-in covers, sorted.
func Connectors() []string {
	storeMu.Lock()
	defer storeMu.Unlock()
	all, _ := listLocked()
	var out []string
	for _, s := range all {
		for name := range s.Connectors {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

// OnToken runs, in the background, after a connector gets a new access token.
var OnToken func(server string)

func tokenChanged(server string) {
	if OnToken != nil {
		go OnToken(server)
	}
}
