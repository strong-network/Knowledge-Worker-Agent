// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package main

import (
	"errors"
	"log"
	"net"
	"net/http"
	"os"
	"strings"
	"syscall"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/config"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/env"
)

// allowedHosts returns the hostnames and wildcard patterns accepted in the HTTP
// Host header: loopback addresses, the workspace platform's configured domains,
// any explicit non-wildcard KWA_HOST, and KWA_ALLOWED_HOSTS.
func allowedHosts() []string {
	hosts := []string{"localhost", "127.0.0.1", "::1"}
	addDomain := func(raw string) {
		d := strings.ToLower(strings.TrimSpace(raw))
		d = strings.TrimPrefix(d, "https://")
		d = strings.TrimPrefix(d, "http://")
		if i := strings.IndexByte(d, '/'); i >= 0 {
			d = d[:i]
		}
		if h, _, err := net.SplitHostPort(d); err == nil {
			d = h
		}
		d = strings.Trim(d, "[]")
		if d == "" {
			return
		}
		hosts = append(hosts, d, "*."+d)
	}
	addDomain(os.Getenv("STRONG_NETWORK_WORKSPACE_APPS_DOMAIN"))
	addDomain(os.Getenv("STRONG_NETWORK_DOMAIN"))

	if h := strings.ToLower(strings.TrimSpace(config.Host)); h != "" && h != "localhost" && h != "0.0.0.0" && h != "::" {
		hosts = append(hosts, strings.Trim(h, "[]"))
	}
	if extra := env.Get("KWA_ALLOWED_HOSTS"); extra != "" {
		for _, part := range strings.Split(extra, ",") {
			if p := strings.ToLower(strings.TrimSpace(part)); p != "" {
				hosts = append(hosts, strings.Trim(p, "[]"))
			}
		}
	}
	return hosts
}

func hostAllowed(rawHost string, allowed []string) bool {
	h := strings.TrimSpace(rawHost)
	if h == "" {
		return false
	}
	if split, _, err := net.SplitHostPort(h); err == nil {
		h = split
	}
	h = strings.ToLower(strings.Trim(h, "[]"))
	if h == "" {
		return false
	}
	for _, a := range allowed {
		if a == "*" || h == a {
			return true
		}
		if strings.HasPrefix(a, "*.") {
			suffix := a[1:] // ".example.com"
			if len(h) > len(suffix) && strings.HasSuffix(h, suffix) {
				return true
			}
		}
	}
	return false
}

// refuseUntrustedHost blocks DNS rebinding attacks where an attacker points an
// arbitrary domain at 127.0.0.1 so Origin matches Host and bypasses CSRF checks.
func refuseUntrustedHost(allowed []string, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !hostAllowed(r.Host, allowed) {
			log.Printf("Refused request with untrusted Host %q (%s %s)", r.Host, r.Method, r.URL.Path)
			http.Error(w, "Untrusted Host header", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// refuseCrossOrigin refuses a request that can change something (any method
// but GET, HEAD and OPTIONS) when a browser sends it from another origin. The
// API has no authentication, so a page on any site the owner visits could
// otherwise act through their browser: start an agent, add a connector that
// runs a command, write files. A browser says where a request comes from
// (Sec-Fetch-Site, or Origin against Host); a client outside one, such as the
// agent's own tools, sends neither and isn't refused.
func refuseCrossOrigin(h http.Handler) http.Handler {
	p := http.NewCrossOriginProtection()
	p.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.Printf("Refused a cross-origin %s %s (Sec-Fetch-Site %q, Origin %q)", r.Method, r.URL.Path, r.Header.Get("Sec-Fetch-Site"), r.Header.Get("Origin"))
		http.Error(w, "Cross-origin request refused", http.StatusForbidden)
	}))
	return p.Handler(h)
}

// listenAll listens on every address. Any but the first may be missing, as
// ::1 is where IPv6 is off, and then nothing can connect over it either.
func listenAll(addrs []string) ([]net.Listener, error) {
	var ls []net.Listener
	for i, a := range addrs {
		l, err := net.Listen("tcp", a)
		if err == nil {
			ls = append(ls, l)
			continue
		}
		if i > 0 && (errors.Is(err, syscall.EADDRNOTAVAIL) || errors.Is(err, syscall.EAFNOSUPPORT)) {
			log.Printf("Not listening on %s: %v", a, err)
			continue
		}
		for _, l := range ls {
			l.Close()
		}
		return nil, err
	}
	return ls, nil
}
