// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package analytics

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// These read the frontend's source: what Pendo may see depends on where it's
// loaded and on the main page's title, which it can't be told to leave out.

const frontend = "../../frontend"

// sourceFiles returns the frontend's .ts and .vue files, relative to src.
func sourceFiles(t *testing.T) map[string]string {
	t.Helper()
	src := filepath.Join(frontend, "src")
	out := map[string]string{}
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !(strings.HasSuffix(path, ".ts") || strings.HasSuffix(path, ".vue")) {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(src, path)
		out[filepath.ToSlash(rel)] = string(b)
		return nil
	})
	if err != nil || len(out) == 0 {
		t.Fatalf("read %s: %v", src, err)
	}
	return out
}

func matching(files map[string]string, re *regexp.Regexp, allowed func(string) bool) []string {
	var bad []string
	for name, text := range files {
		if re.MatchString(text) && !allowed(name) {
			bad = append(bad, name)
		}
	}
	return bad
}

func TestMainPageTitleIsFixed(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(frontend, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "<title>Knowledge Worker Agent</title>") {
		t.Error("index.html's title changed: Pendo records the main page's title")
	}
	// The windows that set their own title never load Pendo.
	others := map[string]bool{"DocWindowApp.vue": true, "GuestApp.vue": true}
	if bad := matching(sourceFiles(t), regexp.MustCompile(`document\.title\s*=[^=]`), func(n string) bool { return others[n] }); len(bad) > 0 {
		t.Errorf("%v set the page title, which Pendo would record; only the document window and shared chats may", bad)
	}
}

func TestOnlyTheAnalyticsFolderTalksToPendo(t *testing.T) {
	inFolder := func(n string) bool { return strings.HasPrefix(n, "analytics/") }
	if bad := matching(sourceFiles(t), regexp.MustCompile(`\bpendo\s*[.\[]|['"]pendo['"]`), inFolder); len(bad) > 0 {
		t.Errorf("%v use Pendo directly; use track() from src/analytics, whose events are listed", bad)
	}
}

func TestOnlyTheMainAppStartsAnalytics(t *testing.T) {
	files := sourceFiles(t)
	if bad := matching(files, regexp.MustCompile(`\bstartAnalytics\s*\(`), func(n string) bool {
		return n == "App.vue" || strings.HasPrefix(n, "analytics/")
	}); len(bad) > 0 {
		t.Errorf("%v start analytics; only the main app may", bad)
	}
	if !strings.Contains(files["App.vue"], "startAnalytics(") {
		t.Error("App.vue doesn't start analytics")
	}
	for _, n := range []string{"GuestApp.vue", "DocWindowApp.vue", "main.ts"} {
		if strings.Contains(files[n], "analytics") {
			t.Errorf("%s mentions analytics; shared chats and the document window never load Pendo", n)
		}
	}
}
