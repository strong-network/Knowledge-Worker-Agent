// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package chat

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/strong-network/Knowledge-Worker-Agent/internal/config"
	"github.com/strong-network/Knowledge-Worker-Agent/internal/db"
)

// A Code Mode program that called two connectors, as opencode 2.2.5 printed it
// (the bulky provider fields and the long output are trimmed).
const codeModeTwoConnectors = `{"type":"tool_use","timestamp":1793448594351,"sessionID":"ses_cm","part":{"partID":"prt_1","sessionID":"ses_cm","messageID":"msg_1","type":"tool","id":"toolu_cm","tool":"execute","state":{"status":"completed","input":{"code":"const [a,b] = await Promise.all([\n tools[\"microsoft-learn\"].microsoft_docs_search({query:\"Azure Functions timeout\"}),\n tools.deepwiki.ask_wiki_question({repoName:\"facebook/react\",question:\"What is this repo about?\"})]);\nreturn {first:a.results?.[0]?.title, b:b.result};"},"output":"{\"first\":\"Azure Functions hosting options\"}","metadata":{"metadata":{"toolCalls":[{"tool":"microsoft-learn.microsoft_docs_search","status":"completed","input":{"query":"Azure Functions timeout"}},{"tool":"deepwiki.ask_wiki_question","status":"completed","input":{"repoName":"facebook/react","question":"What is this repo about?"}}],"truncated":false}},"time":{"start":1,"end":2}}}}`

func TestCodeModeCallsBecomeRows(t *testing.T) {
	ev := ParseOpencodeJSONL(codeModeTwoConnectors)
	if ev == nil || ev.Tool != "execute" {
		t.Fatalf("event = %+v", ev)
	}
	if len(ev.Calls) != 2 {
		t.Fatalf("calls = %d, want 2", len(ev.Calls))
	}
	first, second := ev.Calls[0], ev.Calls[1]
	if first.Tool != "microsoft-learn_microsoft_docs_search" || second.Tool != "deepwiki_ask_wiki_question" {
		t.Errorf("tools = %q, %q; want the 1.x <server>_<tool> names", first.Tool, second.Tool)
	}
	if first.CallID != "toolu_cm/0" || second.CallID != "toolu_cm/1" {
		t.Errorf("call ids = %q, %q", first.CallID, second.CallID)
	}
	if first.Args["query"] != "Azure Functions timeout" {
		t.Errorf("args = %v", first.Args)
	}
	for _, c := range ev.Calls {
		if c.Kind != "tool_done" || !c.Success || c.SessionID != "ses_cm" {
			t.Errorf("row = %+v", c)
		}
		// The result belongs to the program, not to either call.
		if c.Output != "" {
			t.Errorf("row %s carries the program's output", c.Tool)
		}
	}
	// The rows attribute to their connectors the way 1.x's calls did.
	servers := []string{"deepwiki", "microsoft-learn"}
	for _, c := range ev.Calls {
		if server, _ := splitMcpTool(c.Tool, servers); server == "" {
			t.Errorf("%s is not attributed to a connector", c.Tool)
		}
	}
}

func codeModeLine(calls, output string, programFailed bool) string {
	errFlag := ""
	if programFailed {
		errFlag = `,"error":true`
	}
	return `{"type":"tool_use","sessionID":"ses_cm","part":{"id":"toolu_x","tool":"execute","state":{"status":"completed",` +
		`"input":{"code":"..."},"output":` + output + `,"metadata":{"metadata":{"toolCalls":[` + calls + `]` + errFlag + `}}}}}`
}

func TestCodeModeSingleCallCarriesOutput(t *testing.T) {
	ev := ParseOpencodeJSONL(codeModeLine(`{"tool":"opencode.list_mcp_resources","status":"completed"}`, `"{\"resources\":[]}"`, false))
	if len(ev.Calls) != 1 {
		t.Fatalf("calls = %d", len(ev.Calls))
	}
	row := ev.Calls[0]
	if row.Tool != "list_mcp_resources" {
		t.Errorf("tool = %q; opencode's own tools have no prefix", row.Tool)
	}
	if row.Output != `{"resources":[]}` {
		t.Errorf("output = %q", row.Output)
	}
}

func TestCodeModeFailedCalls(t *testing.T) {
	calls := `{"tool":"search","status":"completed","input":{"query":"jira"}},` +
		`{"tool":"atlassian.getJiraIssue","status":"error","input":{"issueIdOrKey":"EXAMPLE-1"}}`
	ev := ParseOpencodeJSONL(codeModeLine(calls, `"ToolFailure: issue not found"`, true))
	if len(ev.Calls) != 1 {
		t.Fatalf("calls = %d, want the failed call's row only", len(ev.Calls))
	}
	failed := ev.Calls[0]
	if failed.Kind != "tool_done" || failed.Success || failed.Output != "ToolFailure: issue not found" {
		t.Errorf("failed row = %+v", failed)
	}

	denied := ParseOpencodeJSONL(codeModeLine(`{"tool":"atlassian.getJiraIssue","status":"error"}`,
		`"The user rejected permission to use this specific tool call."`, true))
	if denied.Calls[0].Kind != "tool_blocked" {
		t.Errorf("a refused call is %q, want tool_blocked", denied.Calls[0].Kind)
	}

	// A call still running when the program ended did not complete.
	cut := ParseOpencodeJSONL(codeModeLine(`{"tool":"deepwiki.ask_wiki_question","status":"running"}`, `"interrupted"`, true))
	if cut.Calls[0].Success {
		t.Error("a call that never finished is shown as a success")
	}
}

func TestCodeModeProgramWithoutCalls(t *testing.T) {
	ev := ParseOpencodeJSONL(codeModeLine("", `"2"`, false))
	if ev.Calls != nil || ev.Tool != "execute" || !ev.Success {
		t.Errorf("event = %+v; a program that calls nothing is one row", ev)
	}
	failed := ParseOpencodeJSONL(codeModeLine("", `"ReferenceError: Unknown identifier 'require'."`, true))
	if failed.Success {
		t.Error("a failed program is shown as a success")
	}
}

// Looking up connector tools gets no row of its own: the call that follows
// says more. A lookup that failed, or a program that failed after one, still
// shows.
func TestCodeModeLeavesOutToolSearches(t *testing.T) {
	search := `{"tool":"search","status":"completed","input":{"query":"echo"}}`

	ev := ParseOpencodeJSONL(codeModeLine(search+`,{"tool":"spike.echo","status":"completed","input":{"text":"abc"}}`, `"abc"`, false))
	if len(ev.Calls) != 1 || ev.Calls[0].Tool != "spike_echo" || ev.Calls[0].Output != "abc" {
		t.Errorf("search then a call: %+v, want the call's row with the program's output", ev.Calls)
	}

	only := ParseOpencodeJSONL(codeModeLine(search, `"{\"items\":[]}"`, false))
	if only.Calls == nil || len(only.Calls) != 0 {
		t.Errorf("a program that only searched: %+v, want no rows", only.Calls)
	}

	broken := ParseOpencodeJSONL(codeModeLine(search, `"TypeError: x is undefined"`, true))
	if broken.Calls != nil || broken.Success {
		t.Errorf("a program that failed after a search: %+v, want the program's own failed row", broken)
	}

	failed := ParseOpencodeJSONL(codeModeLine(`{"tool":"search","status":"error"}`, `"search failed"`, true))
	if len(failed.Calls) != 1 || failed.Calls[0].Tool != "search" || failed.Calls[0].Success {
		t.Errorf("a failed search: %+v, want its row", failed.Calls)
	}
}

// A tool another server happens to name "execute" is not a program: only the
// bare 2.x tool is expanded.
func TestCodeModeOnlyForTheExecuteTool(t *testing.T) {
	line := strings.Replace(codeModeTwoConnectors, `"tool":"execute"`, `"tool":"shell_execute"`, 1)
	if ev := ParseOpencodeJSONL(line); ev.Calls != nil {
		t.Errorf("calls = %d for shell_execute", len(ev.Calls))
	}
}

func TestStripSystemReminders(t *testing.T) {
	// A reply Haiku gave on the first 2.x turn of a conversation started on 1.x.
	copied := "<system-reminder>\nThe Code Mode tool catalog has been updated. I can now use `execute` to call tools.\n</system-reminder>\n\n**note.txt contains:**\n```\nhello-from-v1\n```"
	if got := stripSystemReminders(copied); got != "**note.txt contains:**\n```\nhello-from-v1\n```" {
		t.Errorf("stripped = %q", got)
	}
	plain := "No notes here, just <b>text</b>."
	if got := stripSystemReminders(plain); got != plain {
		t.Errorf("changed a plain reply: %q", got)
	}
	// An unclosed tag is not a copied block; leave it.
	open := "<system-reminder> is a tag opencode uses"
	if got := stripSystemReminders(open); got != open {
		t.Errorf("changed an unclosed tag: %q", got)
	}
	only := `{"type":"text","sessionID":"s","part":{"type":"text","text":"<system-reminder>catalog</system-reminder>\n"}}`
	if ev := ParseOpencodeJSONL(only); ev != nil {
		t.Errorf("a reply that was only a copied note produced %+v", ev)
	}
}

// The stream shows a program's calls as rows of their own, each with its
// tool_call, and never the program itself; a program that only looked up
// tools shows nothing.
func TestRunStreamExpandsCodeMode(t *testing.T) {
	tmp := t.TempDir()
	if err := db.Init(filepath.Join(tmp, "test.db")); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	folder := filepath.Join(tmp, "chat")
	if err := os.Mkdir(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(tmp, "out.jsonl")
	searchOnly := codeModeLine(`{"tool":"search","status":"completed","input":{"query":"docs"}}`, `"{\"items\":[]}"`, false)
	if err := os.WriteFile(out, []byte(searchOnly+"\n"+codeModeTwoConnectors+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(tmp, "opencode")
	script := "#!/bin/sh\n" +
		"case \"$1\" in --version) echo 'opencode v2.2.5'; exit 0;; serve) exit 1;; esac\n" +
		"cat " + out + "\n"
	if err := os.WriteFile(bin, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("KWA_OPENCODE_AUTO_UPDATE", "false")
	t.Setenv("KWA_HOME", filepath.Join(tmp, "home"))
	t.Setenv("KWA_OPENCODE_INSTALL_DIR", filepath.Join(tmp, "install"))
	prevEnsured, prevBin, prevWS := opencodeEnsured, config.OpencodeBin, config.Workspace
	opencodeEnsured = false
	t.Cleanup(func() { opencodeEnsured, config.OpencodeBin, config.Workspace = prevEnsured, prevBin, prevWS })
	config.Workspace, config.OpencodeBin = tmp, bin

	cfg := config.SessionConfig{Backend: config.BackendOpencode, Workdir: folder, Model: "github-copilot/claude-sonnet-5.5", Yolo: true}
	if err := db.CreateSession("cm-test", cfg); err != nil {
		t.Fatal(err)
	}
	events, _ := RunStream("cm-test", "hello", cfg)
	var got []string
	timeout := time.After(30 * time.Second)
	for done := false; !done; {
		select {
		case ev, ok := <-events:
			if !ok {
				done = true
				break
			}
			if strings.HasPrefix(ev.Kind, "tool_") {
				got = append(got, ev.Kind+" "+ev.CallID+" "+ev.Tool)
			}
		case <-timeout:
			t.Fatal("timed out waiting for the fake opencode stream")
		}
	}
	want := []string{
		"tool_call toolu_cm/0 microsoft-learn_microsoft_docs_search",
		"tool_done toolu_cm/0 microsoft-learn_microsoft_docs_search",
		"tool_call toolu_cm/1 deepwiki_ask_wiki_question",
		"tool_done toolu_cm/1 deepwiki_ask_wiki_question",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("events:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// A call an Access setting refuses shows as blocked, with where to allow it:
// a policy's refusal is among the program's calls, and a hidden tool only in
// its output. Other unknown tools, and other failures, aren't blocked.
func TestCodeModeCallsAnAccessSettingRefused(t *testing.T) {
	old := AccessHint
	AccessHint = func(server, tool string) string {
		if server == "m365-mail" && (tool == "SendMail" || tool == "DeleteMessage") {
			return "Turned off in Connectors > Mail > Access."
		}
		return ""
	}
	t.Cleanup(func() { AccessHint = old })

	calls := `{"tool":"m365-mail.GetMessage","status":"completed"},{"tool":"m365-mail.SendMail","status":"error"},{"tool":"atlassian.getJiraIssue","status":"error"}`
	output := `"[\"fulfilled\",\"rejected: Blocked by configuration policy\",\"rejected: not found\",` +
		`\"rejected: Unknown tool 'm365-mail.DeleteMessage'. Did you mean ...\",\"rejected: Unknown tool 'm365-mail.MadeUp'\"]"`
	ev := ParseOpencodeJSONL(codeModeLine(calls, output, false))
	got := map[string]string{}
	for _, c := range ev.Calls {
		got[c.Tool] = c.Kind + "|" + c.Hint
	}
	want := map[string]string{
		"m365-mail_GetMessage":    "tool_done|",
		"m365-mail_SendMail":      "tool_blocked|Turned off in Connectors > Mail > Access.",
		"atlassian_getJiraIssue":  "tool_blocked|", // the program's output says a call was blocked by policy
		"m365-mail_DeleteMessage": "tool_blocked|Turned off in Connectors > Mail > Access.",
	}
	if len(got) != len(want) {
		t.Fatalf("rows %v", got)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s: %q, want %q", k, got[k], v)
		}
	}

	// A program whose only call was to a hidden tool is that call's row.
	only := ParseOpencodeJSONL(codeModeLine(``, `"Error: Unknown tool 'm365-mail.SendMail'."`, true))
	if len(only.Calls) != 1 || only.Calls[0].Kind != "tool_blocked" || only.Calls[0].Tool != "m365-mail_SendMail" {
		t.Errorf("hidden call alone: %+v", only.Calls)
	}
}

// issuerMismatch is how opencode reports a call a Microsoft server refused.
const issuerMismatch = `MCP tool "copilot_chat" on server "m365-copilot" failed: Issuer mismatch in authorization server metadata ` +
	`(RFC 8414 §3.3): expected "https://login.microsoftonline.com/organizations/v2.0", received "https://login.microsoftonline.com/{tenantid}/v2.0"`

// A failed call that opencode reports as an issuer mismatch carries why
// Microsoft refused it, for a connector KWA keeps the sign-in for. Other
// failures, other connectors and calls that worked carry nothing.
func TestMicrosoftRefusalExplainsTheCall(t *testing.T) {
	stubMcpServers(t, []string{"m365-copilot", "atlassian", "other-ms"}, nil)
	old := MicrosoftRefusal
	MicrosoftRefusal = func(server string) string {
		if server == "m365-copilot" {
			return "Microsoft blocked this request."
		}
		return ""
	}
	t.Cleanup(func() { MicrosoftRefusal = old })

	_, frames := runTurn(t, []*Event{
		{Kind: "tool_done", CallID: "c1", Tool: "m365-copilot_copilot_chat", Output: issuerMismatch},
		{Kind: "tool_done", CallID: "c2", Tool: "m365-copilot_copilot_chat", Output: "rate limited"},
		{Kind: "tool_done", CallID: "c3", Tool: "m365-copilot_copilot_chat", Success: true, Output: issuerMismatch},
		{Kind: "tool_done", CallID: "c4", Tool: "atlassian_getJiraIssue", Output: issuerMismatch},
		{Kind: "tool_done", CallID: "c5", Tool: "other-ms_search", Output: issuerMismatch},
		{Kind: "tool_done", CallID: "c6", Tool: "read", Output: issuerMismatch},
		{Kind: "tool_done", CallID: "c7", Tool: "m365-copilot_copilot_chat", Output: "fetch https://login.microsoftonline.com/x: timeout"},
	}, nil)
	got := map[string]string{}
	for _, f := range frames {
		if f["type"] == "tool_done" {
			got[f["call_id"].(string)], _ = f["hint"].(string)
		}
	}
	want := map[string]string{"c1": "Microsoft blocked this request.", "c2": "", "c3": "", "c4": "", "c5": "", "c6": "", "c7": ""}
	for id, w := range want {
		if got[id] != w {
			t.Errorf("%s: hint %q, want %q", id, got[id], w)
		}
	}
}
