// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package entra

import (
	"context"
	"log"
	"sort"
	"sync"
	"time"
)

const (
	// refreshBefore is how long before an access token expires it's replaced.
	refreshBefore = 10 * time.Minute
	// busyLimit is how close to expiry a refresh still waits for a running
	// turn: a new token makes opencode reconnect the connector, which could cut
	// a call in progress.
	busyLimit = 2 * time.Minute
	tick      = time.Minute
)

var startOnce sync.Once

// StartRefresher keeps every Microsoft sign-in fresh while the server runs.
// busy reports whether a turn is running.
func StartRefresher(busy func() bool) {
	startOnce.Do(func() {
		go func() {
			restore(context.Background())
			for {
				refreshDue(context.Background(), time.Now(), busy)
				time.Sleep(tick)
			}
		}()
	})
}

// retryFailed is how long a connector whose API Microsoft refused waits
// before it's tried again: an administrator may approve it meanwhile.
const retryFailed = 15 * time.Minute

// restore gives opencode back a token it no longer holds, such as after its
// database was replaced. A token about to expire is left to refreshDue.
func restore(ctx context.Context) {
	storeMu.Lock()
	all, err := listLocked()
	storeMu.Unlock()
	if err != nil {
		log.Printf("[entra] list sign-ins: %v", err)
		return
	}
	for _, s := range all {
		if s.Failed != "" {
			continue
		}
		for name, c := range s.Connectors {
			if c.Failed != "" || c.AccessToken == "" || time.Until(c.ExpiresAt) < refreshBefore {
				continue
			}
			cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
			if has, err := signedIn(cctx, name); err == nil && !has {
				if err := hand(cctx, name, s.ClientID, *c); err != nil {
					log.Printf("[entra] %s: hand the token to opencode: %v", name, err)
				}
			}
			cancel()
		}
	}
}

// refreshDue renews each access token that expires within refreshBefore, and
// tries again each connector whose API was refused retryFailed ago, then hands
// the new tokens to opencode. While busy, a renewal waits, until busyLimit.
func refreshDue(ctx context.Context, now time.Time, busy func() bool) {
	storeMu.Lock()
	all, err := listLocked()
	storeMu.Unlock()
	if err != nil {
		log.Printf("[entra] list sign-ins: %v", err)
		return
	}
	for _, s := range all {
		refreshApp(ctx, s.app(), now, busy)
	}
}

func refreshApp(ctx context.Context, app App, now time.Time, busy func() bool) {
	type handoff struct {
		name string
		c    Connector
	}
	var hands []handoff
	appMu.Lock()
	storeMu.Lock()
	s, err := loadLocked(app)
	storeMu.Unlock()
	if err != nil || s == nil || s.Failed != "" {
		appMu.Unlock()
		return
	}
	names := make([]string, 0, len(s.Connectors))
	for name := range s.Connectors {
		names = append(names, name)
	}
	sort.Strings(names)
	changed := false
	for _, name := range names {
		c := s.Connectors[name]
		left := c.ExpiresAt.Sub(now)
		due := c.Failed == "" && left <= refreshBefore
		wait := retryFailed
		if c.Unanswered {
			wait = 0
		}
		retry := c.Failed != "" && now.Sub(c.FailedAt) >= wait
		if !due && !retry {
			continue
		}
		if due && left > busyLimit && busy != nil && busy() {
			continue
		}
		cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		err := renew(cctx, s, name, Target{ServerURL: c.ServerURL, Scopes: c.Scopes}, now, false)
		cancel()
		changed = true
		if err != nil {
			log.Printf("[entra] %s: refresh: %v", name, err)
			if s.Failed != "" {
				break
			}
			continue
		}
		hands = append(hands, handoff{name, *c})
	}
	if changed {
		storeMu.Lock()
		err = saveLocked(s)
		storeMu.Unlock()
	}
	if err != nil {
		appMu.Unlock()
		log.Printf("[entra] save the sign-in of %s: %v", s.Account, err)
		return
	}
	// Under appMu, so a sign-out waits until opencode has the tokens, and then
	// removes them.
	var handed []string
	for _, h := range hands {
		cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		if err := hand(cctx, h.name, s.ClientID, h.c); err != nil {
			log.Printf("[entra] %s: hand the token to opencode: %v", h.name, err)
		} else {
			log.Printf("[entra] %s: refreshed, valid until %s", h.name, h.c.ExpiresAt.Format(time.RFC3339))
			handed = append(handed, h.name)
		}
		cancel()
	}
	appMu.Unlock()
	for _, name := range handed {
		tokenChanged(name)
	}
}
