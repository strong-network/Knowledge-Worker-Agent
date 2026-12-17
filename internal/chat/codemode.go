// Copyright 2026 Citrix Systems, Inc.
// SPDX-License-Identifier: Apache-2.0

package chat

import (
	"regexp"
	"strconv"
	"strings"
)

// opencode 2.x "Code Mode".
//
// On 2.x the model does not call connector (MCP) tools one by one. It writes a
// short program and runs it with a single `execute` tool, and the program
// calls the connectors. The JSON stream reports that as one `execute` call
// whose input is the program; the calls the program made are listed in the
// tool's metadata, in the order they started:
//
//	state.metadata.metadata.toolCalls: [
//	  {"tool": "microsoft-learn.microsoft_docs_search", "status": "completed", "input": {...}},
//	  {"tool": "search", "status": "completed", "input": {"query": "..."}},
//	]
//
// A row reading "execute" over a program tells the user nothing, and the
// connectors bar would stay dark, because it attributes calls by the
// `<server>_<tool>` names 1.x gave connector tools. So each listed call
// becomes a row of its own, under the name 1.x would have used. opencode does
// not report a result per call, only the program's, so a row carries that
// result only when it is the program's one call, or when it failed (the
// program's output then holds the error).
//
// A program that calls nothing is plain computation and stays one row. A
// successful `search`, which looks up connector tools in Code Mode's catalog,
// gets no row: the catalog lists only connectors, so the model searches before
// nearly every connector call, and the call that follows says more.

// codeModeTool is the 2.x tool that runs a Code Mode program.
const codeModeTool = "execute"

// codeModeSearch is Code Mode's function that looks up tools in its catalog.
const codeModeSearch = "search"

// codeModeCalls returns the rows standing in for one finished `execute` call:
// one per call its program made, none for a program that only looked up tools,
// or nil when it made no calls and the call should be shown as itself.
func codeModeCalls(callID, sid string, state map[string]any, output string) []*Event {
	calls := codeModeToolCalls(state)
	hidden := hiddenCalls(callID, sid, output)
	if len(calls) == 0 {
		if len(hidden) == 0 {
			return nil
		}
		return hidden
	}
	shown := 0
	for _, c := range calls {
		if !isToolSearch(c) {
			shown++
		}
	}
	if shown == 0 && len(hidden) == 0 {
		if codeModeFailed(state) {
			return nil
		}
		return []*Event{}
	}
	rows := make([]*Event, 0, shown+len(hidden))
	for i, c := range calls {
		name := strings.TrimSpace(strOr(c, "tool"))
		if name == "" || isToolSearch(c) {
			continue
		}
		args, _ := c["input"].(map[string]any)
		ok := strOr(c, "status") == "completed"
		row := &Event{
			Kind:      "tool_done",
			CallID:    callID + "/" + strconv.Itoa(i),
			Tool:      codeModeToolName(name),
			Args:      args,
			Success:   ok,
			SessionID: sid,
		}
		if !ok || shown == 1 {
			row.Output = output
		}
		if !ok {
			if ns, tool, isConnector := strings.Cut(name, "."); isConnector && ns != "opencode" && AccessHint != nil {
				row.Hint = AccessHint(ns, tool)
			}
			if row.Hint != "" || isPermissionDenied(output) {
				row.Kind = "tool_blocked"
			}
		}
		rows = append(rows, row)
	}
	return append(rows, hidden...)
}

// AccessHint says where a refused call of a connector's tool can be allowed,
// or "" when its Access setting doesn't refuse it. The connector settings
// provide it.
var AccessHint func(server, tool string) string

// MicrosoftRefusal says why Microsoft refused a call to a connector KWA keeps
// the Microsoft sign-in for, or "" when it keeps none for it. The connector
// sign-in provides it.
var MicrosoftRefusal func(server string) string

// refusalHint explains a failed call whose error misleads. A Microsoft server
// answers a call it refuses, such as one a Conditional Access policy blocks,
// with a 401; opencode then starts a sign-in of its own, which can't read
// Microsoft Entra's metadata, and reports that failure instead: "Issuer
// mismatch in authorization server metadata", naming login.microsoftonline.com.
func refusalHint(server, output string) string {
	if MicrosoftRefusal == nil || !strings.Contains(output, "Issuer mismatch") || !strings.Contains(output, "login.microsoftonline.com") {
		return ""
	}
	return MicrosoftRefusal(server)
}

// unknownTool matches Code Mode's answer to a call of a tool that isn't in its
// catalog: "Unknown tool 'server.tool'".
var unknownTool = regexp.MustCompile(`Unknown tool '([^'.\s]+)\.([^'\s]+)'`)

// hiddenCalls are the calls a program made to connector tools an Access
// setting keeps out of the catalog. They aren't among the program's calls,
// only in its output, as unknown tools; a name the model made up isn't one.
func hiddenCalls(callID, sid, output string) []*Event {
	if AccessHint == nil || !strings.Contains(output, "Unknown tool") {
		return nil
	}
	var rows []*Event
	seen := map[string]bool{}
	for _, m := range unknownTool.FindAllStringSubmatch(output, -1) {
		ns, tool := m[1], m[2]
		if ns == "opencode" || seen[ns+"."+tool] {
			continue
		}
		seen[ns+"."+tool] = true
		hint := AccessHint(ns, tool)
		if hint == "" {
			continue
		}
		rows = append(rows, &Event{
			Kind:      "tool_blocked",
			CallID:    callID + "/hidden/" + strconv.Itoa(len(rows)),
			Tool:      codeModeToolName(ns + "." + tool),
			Output:    "Turned off by the connector's Access setting.",
			Hint:      hint,
			SessionID: sid,
		})
	}
	return rows
}

// isToolSearch reports whether a call is a successful lookup in Code Mode's
// catalog. A failed one keeps its row.
func isToolSearch(c map[string]any) bool {
	return strings.TrimSpace(strOr(c, "tool")) == codeModeSearch && strOr(c, "status") == "completed"
}

// codeModeToolCalls reads the calls a program made out of the tool state. The
// list sits one level down, under the tool's own metadata.
func codeModeToolCalls(state map[string]any) []map[string]any {
	meta, _ := state["metadata"].(map[string]any)
	if inner, ok := meta["metadata"].(map[string]any); ok {
		meta = inner
	}
	list, _ := meta["toolCalls"].([]any)
	calls := make([]map[string]any, 0, len(list))
	for _, item := range list {
		if c, ok := item.(map[string]any); ok {
			calls = append(calls, c)
		}
	}
	return calls
}

// codeModeFailed reports whether a program failed. opencode marks the call
// completed either way and flags a failed program in the metadata.
func codeModeFailed(state map[string]any) bool {
	meta, _ := state["metadata"].(map[string]any)
	if inner, ok := meta["metadata"].(map[string]any); ok {
		meta = inner
	}
	failed, _ := meta["error"].(bool)
	return failed
}

// codeModeToolName names a call the way 1.x named the same tool. A program
// reaches a connector's tool as `<server>.<tool>`, which 1.x called
// `<server>_<tool>`; opencode's own tools sit under `opencode.` and had no
// prefix. Code Mode's own functions (`search`, `fetch`) keep their names.
func codeModeToolName(name string) string {
	ns, tool, ok := strings.Cut(name, ".")
	if !ok || ns == "" || tool == "" {
		return name
	}
	if ns == "opencode" {
		return tool
	}
	return ns + "_" + tool
}

// systemReminder matches a block of opencode's own notes to the model. 2.x
// sends a change to the model's instructions or tool catalog as a message
// wrapped in these tags, and the first turn of a conversation started on 1.x
// receives one. A small model sometimes copies the block into its reply; it is
// never meant for the user.
var systemReminder = regexp.MustCompile(`(?s)<system-reminder>.*?</system-reminder>\s*`)

// stripSystemReminders removes copied notes from a reply.
func stripSystemReminders(text string) string {
	if !strings.Contains(text, "<system-reminder>") {
		return text
	}
	return systemReminder.ReplaceAllString(text, "")
}
