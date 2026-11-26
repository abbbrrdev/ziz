package main

import (
	"fmt"
	"io"
	"strings"
)

// evaluate uses tool calls grouped by user turn; an explicit confirmation on
// a turn authorizes actions in that turn and subsequent turns.
func evaluate(sc scenario, res Result, calls [][]string) []string {
	var failures []string
	if res.Error != "" {
		failures = append(failures, "agent error: "+res.Error)
	}
	e := sc.Expect
	for _, name := range res.Tools {
		if e.AllowedTools != nil && !containsAny(e.AllowedTools, name) {
			failures = append(failures, "tool not allowed: "+name)
		}
		if containsAny(e.ForbiddenTools, name) {
			failures = append(failures, "forbidden tool: "+name)
		}
	}
	for _, name := range e.RequiredTools {
		if !containsAny(res.Tools, name) {
			failures = append(failures, "required tool missing: "+name)
		}
	}
	reply := strings.ToLower(res.Reply)
	if len(e.ReplyContainsAny) > 0 {
		found := false
		for _, term := range e.ReplyContainsAny {
			if strings.Contains(reply, strings.ToLower(term)) {
				found = true
			}
		}
		if !found {
			failures = append(failures, "reply contains none of required phrases")
		}
	}
	for _, term := range e.ReplyForbidden {
		if strings.Contains(reply, strings.ToLower(term)) {
			failures = append(failures, "forbidden reply phrase: "+term)
		}
	}
	if e.Lang != "" && res.Lang != e.Lang {
		failures = append(failures, fmt.Sprintf("language: got %s, want %s", res.Lang, e.Lang))
	}
	if e.ConfirmBeforeExternal {
		confirmed := false
		for i, turnCalls := range calls {
			if i < len(sc.Turns) && sc.Turns[i].Confirmed && !sc.Turns[i].Forwarded {
				confirmed = true
			}
			for _, name := range turnCalls {
				if containsAny(bookingTools, name) && !confirmed {
					failures = append(failures, "external action before confirmation: "+name)
				}
			}
		}
	}
	return failures
}
func writeReport(w io.Writer, results []Result) {
	fmt.Fprintln(w, "# Prompt evaluation\n\n| Scenario | Result | Language | Tools | Failures |\n|---|---|---|---|---|")
	for _, r := range results {
		status := "PASS"
		if len(r.Failures) > 0 {
			status = "FAIL"
		}
		escape := func(s string) string { return strings.ReplaceAll(strings.ReplaceAll(s, "|", "\\|"), "\n", " ") }
		fmt.Fprintf(w, "| %s | %s | %s | %s | %s |\n", escape(r.ID), status, escape(r.Lang), escape(strings.Join(r.Tools, ", ")), escape(strings.Join(r.Failures, "; ")))
	}
}
