// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package mcpauth

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/db"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/entra"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/mcp"
)

// Stand-ins that tests replace.
var (
	remoteURL       = mcp.RemoteURL
	oauthScope      = mcp.OAuthScope
	detectEntra     = entra.Detect
	entraConnectors = mcp.EntraConnectors
	declaredApp     = mcp.EntraApp
)

// microsoftTarget reports whether the connector signs in with Microsoft Entra
// ID, and what to ask Microsoft for. isEntra is false for any other connector,
// and when its metadata can't be read.
func microsoftTarget(ctx context.Context, server string) (target entra.Target, isEntra bool, err error) {
	u, ok := remoteURL(server)
	if !ok {
		return entra.Target{}, false, nil
	}
	target, isEntra, err = detectEntra(ctx, u)
	if !isEntra || err != nil {
		return target, isEntra, err
	}
	// Some servers publish a permission Microsoft can't resolve; the entry can name the right one.
	if s := strings.Fields(oauthScope(server)); len(s) > 0 {
		target = target.WithScopes(s)
	}
	return target, true, nil
}

// startEntra starts Knowledge Worker Agent's own Microsoft sign-in when the
// connector signs in with Microsoft Entra ID, which opencode can't. handled is
// false for any other connector, and when its metadata can't be read: opencode
// then signs in, or says why not.
func startEntra(server string) (handled bool, err error) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	target, isEntra, err := microsoftTarget(ctx, server)
	if !isEntra {
		return false, nil
	}
	if err != nil {
		return true, ErrOAuthUnsupported{Msg: fmt.Sprintf("%s signs in with Microsoft, but %v.", server, err)}
	}
	app, ok := entraApp(server)
	if !ok {
		return true, ErrOAuthUnsupported{Msg: fmt.Sprintf("%s signs in with Microsoft, which needs an app registered for "+
			"Knowledge Worker Agent. Ask your administrator to set KWA_ENTRA_CLIENT_ID and KWA_ENTRA_TENANT_ID.", server)}
	}
	p := entra.Begin(server, app, target)

	auth.mu.Lock()
	defer auth.mu.Unlock()
	if (auth.running || auth.cmd != nil) && !auth.done {
		return true, fmt.Errorf("an authentication flow is already in progress")
	}
	auth.resetLocked(server)
	auth.running = true
	auth.entra = p
	auth.verifyURL = p.URL
	auth.startedAt = time.Now()
	flowCtx, stop := context.WithTimeout(context.Background(), authTimeout)
	auth.cancel = stop
	go func() {
		<-flowCtx.Done()
		if !errors.Is(flowCtx.Err(), context.DeadlineExceeded) {
			return
		}
		auth.mu.Lock()
		defer auth.mu.Unlock()
		if auth.entra == p && !auth.done {
			auth.running, auth.done = false, true
			auth.err = "authentication timed out waiting for approval. Retry and approve in your browser."
		}
	}()
	return true, nil
}

// entraApp is the app registration a connector signs in with: its artifact's,
// with the settings for any part the artifact leaves out.
func entraApp(server string) (entra.App, bool) {
	app, _ := entra.Configured()
	id, tenant := declaredApp(server)
	if id != "" {
		app.ClientID = id
	}
	if tenant != "" {
		app.Tenant = tenant
	}
	return entra.NewApp(app.ClientID, app.Tenant)
}

// pendingEntra returns the Microsoft sign-in waiting for its address, if one is.
func pendingEntra() *entra.Pending {
	auth.mu.Lock()
	defer auth.mu.Unlock()
	if auth.entra != nil && !auth.done {
		return auth.entra
	}
	return nil
}

// completeEntra finishes a Microsoft sign-in with the address the user pasted.
// A refused address or code leaves the sign-in waiting, as the sign-in page can
// be opened again; a token opencode didn't take ends it.
func completeEntra(w http.ResponseWriter, p *entra.Pending, pasted string) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	rec, err := p.Complete(ctx, pasted)
	if err != nil && rec == nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	auth.mu.Lock()
	if auth.entra == p && !auth.done {
		auth.running, auth.done = false, true
		auth.success = err == nil
		auth.account = rec.Account
		auth.err = ""
		if err != nil {
			auth.err = err.Error()
		}
		auth.cancel()
	}
	info := snapshotLocked()
	auth.mu.Unlock()
	if err == nil && onAuthSuccess != nil {
		go onAuthSuccess()
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": err == nil, "status_code": http.StatusOK, "info": info, "error": info.Error})
}

func sameApp(a, b entra.App) bool {
	return strings.EqualFold(a.ClientID, b.ClientID) && strings.EqualFold(a.Tenant, b.Tenant)
}

// MicrosoftPeers lists the turned-on connectors whose artifact says they sign
// in with app, for one Microsoft sign-in to cover them all. A connector whose
// metadata can't be read is left out; it can still be signed in to on its own.
func MicrosoftPeers(ctx context.Context, app entra.App) []entra.Peer {
	names := entraConnectors()
	found := make([]*entra.Peer, len(names))
	var wg sync.WaitGroup
	for i, name := range names {
		if a, ok := entraApp(name); !ok || !sameApp(a, app) {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			cctx, cancel := context.WithTimeout(ctx, 20*time.Second)
			defer cancel()
			target, isEntra, err := microsoftTarget(cctx, name)
			if !isEntra || err != nil {
				log.Printf("[entra] %s: left out of the shared sign-in: %v", name, err)
				return
			}
			found[i] = &entra.Peer{Server: name, Target: target}
		}()
	}
	wg.Wait()
	var out []entra.Peer
	for _, p := range found {
		if p != nil {
			out = append(out, *p)
		}
	}
	return out
}

// ConnectorToggled gives a connector the user turns on a token from its app's
// Microsoft sign-in, when there is one, so it's signed in without signing in
// again. One turned off leaves the sign-in, so it isn't renewed for nothing,
// and its token leaves opencode, so signing out of the others can't miss it.
func ConnectorToggled(name string, enabled bool) {
	if !enabled {
		if entra.Leave(name) {
			ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
			defer cancel()
			if err := signOutConnector(ctx, name); err != nil {
				log.Printf("[entra] %s: remove the token from opencode: %v", name, err)
			}
			// Without its token it isn't connected, whatever was cached: turned
			// on again, it's connecting until it has rejoined.
			db.SetMcpStatus(strings.ToLower(strings.TrimSpace(name)), false)
		}
		return
	}
	if id, _ := declaredApp(name); id == "" {
		if _, ok := entra.Configured(); !ok {
			return
		}
	}
	app, ok := entraApp(name)
	if !ok {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	target, isEntra, err := microsoftTarget(ctx, name)
	if !isEntra || err != nil {
		return
	}
	switch err := entra.Join(ctx, name, app, target); {
	case errors.Is(err, entra.ErrNotSignedIn):
	case err != nil:
		log.Printf("[entra] %s: %v", name, err)
	case !turnedOn(name):
		// Turned off again while it joined: leave, as turning it off would have.
		ConnectorToggled(name, false)
	case onAuthSuccess != nil:
		onAuthSuccess()
	}
}

func turnedOn(name string) bool {
	for _, n := range entraConnectors() {
		if strings.EqualFold(n, name) {
			return true
		}
	}
	return false
}

// RefusedCall explains a call Microsoft refused to a connector KWA keeps the
// Microsoft sign-in for, which opencode reports as an issuer mismatch: a
// sign-in that stopped working, a token being renewed, or, with a good token,
// a sign-in policy of the organization, most often one that blocks devices it
// doesn't manage. "" when KWA keeps no sign-in for the connector.
func RefusedCall(server string) string {
	st, ok := entra.Status(server)
	if !ok {
		return ""
	}
	if st.Failed != "" {
		return st.Failed
	}
	if _, _, usable := entra.Token(server); !usable {
		return "Your Microsoft sign-in was being renewed. Try again in a minute."
	}
	return "Microsoft blocked this request, although you're signed in. Most often, your organization's sign-in " +
		"policy (Conditional Access) blocks Microsoft 365 data on devices it doesn't manage. Sign in again in " +
		"Connectors from a device your organization manages, or ask your IT team."
}

// microsoftInstruction tells the model what the misleading error means, so its
// reply doesn't send the user after the connector's configuration.
const microsoftInstruction = `# Microsoft connectors

If a call to a Microsoft connector fails with "Issuer mismatch in authorization server metadata" (expected .../organizations/v2.0, received .../{tenantid}/v2.0), that error is misleading: the connector is set up correctly and the user is signed in, but Microsoft refused the call. Most often, the organization's sign-in policy (Conditional Access) blocks Microsoft 365 data on devices it doesn't manage. Don't retry the call or suggest configuration changes. Tell the user that Microsoft blocked access, and that signing in again from a device the organization manages, or asking their IT team, can fix it.
`

// ModelInstructions returns what the model is told about Microsoft
// connectors, while any connector signs in with KWA's Microsoft sign-in, or "".
func ModelInstructions() string {
	if len(entraConnectors()) == 0 && len(entra.Connectors()) == 0 {
		return ""
	}
	return microsoftInstruction
}
