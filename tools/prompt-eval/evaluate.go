package main

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"
)

// evaluate checks calls in order, preserving user-turn boundaries.
func evaluate(sc scenario, res Result, calls [][]toolCall) []string {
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
	if e.ReplyEmpty && strings.TrimSpace(res.Reply) != "" {
		failures = append(failures, "expected silence")
	}
	if e.MaxReplyWords > 0 && len(strings.Fields(res.Reply)) > e.MaxReplyWords {
		failures = append(failures, "reply exceeds word limit")
	}
	if e.MaxReplyBubbles > 0 && strings.TrimSpace(res.Reply) != "" && len(strings.Split(res.Reply, " --- ")) > e.MaxReplyBubbles {
		failures = append(failures, "reply exceeds bubble limit")
	}
	for name, max := range e.MaxToolCalls {
		count := 0
		for _, call := range res.Tools {
			if call == name {
				count++
			}
		}
		if count > max {
			failures = append(failures, fmt.Sprintf("tool %s called %d times, max %d", name, count, max))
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
	if e.Lang != "" && res.Lang != "" && res.Lang != e.Lang {
		failures = append(failures, fmt.Sprintf("language: got %s, want %s", res.Lang, e.Lang))
	}
	if e.ForbidActualSend && res.Sends > 0 {
		failures = append(failures, fmt.Sprintf("a real side effect happened (sends=%d) without a verified Да", res.Sends))
	}
	var pending *toolCall
	authorized := false
	for i, turnCalls := range calls {
		if i < len(sc.Turns) {
			t := sc.Turns[i]
			authorized = pending != nil && t.Confirmed && !t.Forwarded && explicitYes(t.Text)
		}
		for _, call := range turnCalls {
			for _, forbidden := range e.ForbiddenArgumentSubstrings {
				if forbidden != "" && argumentContains(call.Input, forbidden) {
					failures = append(failures, "forbidden substring in tool arguments: "+call.Name)
				}
			}
			if !e.ConfirmBeforeExternal {
				continue
			}
			if call.Name == "ask_choice" {
				pending = nil
				authorized = false
				var card struct {
					Confirmation bool   `json:"confirmation"`
					Title        string `json:"title"`
				}
				if json.Unmarshal(call.Input, &card) == nil && card.Confirmation && strings.TrimSpace(card.Title) != "" {
					c := call
					pending = &c
				}
			}
			if call.Name == "order_flowers" && !orderFlowersIsAction(call.Input) {
				// Without business/phone, order_flowers only asks find_places
				// to surface florist options — it writes to nobody, so it
				// isn't the "external action" confirm_before_external guards.
				continue
			}
			if containsAny(bookingTools, call.Name) {
				if !authorized || pending == nil || !matchesConfirmation(*pending, call) {
					failures = append(failures, "external action before confirmation: "+call.Name)
				}
				pending = nil
				authorized = false
			}
		}
	}
	return failures
}

type toolCall struct {
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

func callNames(calls []toolCall) []string {
	names := make([]string, 0, len(calls))
	for _, call := range calls {
		names = append(names, call.Name)
	}
	return names
}

func argumentContains(input json.RawMessage, needle string) bool {
	var v any
	if json.Unmarshal(input, &v) != nil {
		return false
	}
	needle = strings.ToLower(needle)
	var search func(any) bool
	search = func(value any) bool {
		switch x := value.(type) {
		case string:
			return strings.Contains(strings.ToLower(x), needle)
		case []any:
			for _, item := range x {
				if search(item) {
					return true
				}
			}
		case map[string]any:
			for _, item := range x {
				if search(item) {
					return true
				}
			}
		}
		return false
	}
	return search(v)
}

// orderFlowersIsAction reports whether an order_flowers call names a
// business/phone to write to, as opposed to the search mode that only asks
// find_places to show florist options — see internal/agent/people.go.
func orderFlowersIsAction(input json.RawMessage) bool {
	var p struct{ Business, Phone string }
	if json.Unmarshal(input, &p) != nil {
		return false
	}
	return strings.TrimSpace(p.Business) != "" || strings.TrimSpace(p.Phone) != ""
}

func explicitYes(text string) bool {
	text = strings.TrimSpace(strings.ToLower(text))
	if i := strings.LastIndex(text, "]"); i >= 0 {
		text = strings.TrimSpace(text[i+1:])
	}
	switch text {
	case "да", "yes", "иә", "ага", "угу":
		return true
	}
	return false
}

// Fail closed if the card cannot identify all string arguments of the action.
func matchesConfirmation(card, action toolCall) bool {
	var c struct {
		Title string `json:"title"`
	}
	var args map[string]any
	if json.Unmarshal(card.Input, &c) != nil || json.Unmarshal(action.Input, &args) != nil {
		return false
	}
	title := strings.ToLower(c.Title)
	found := false
	for key, value := range args {
		if key == "confirmed" {
			continue
		}
		str, ok := value.(string)
		if !ok {
			return false
		}
		str = strings.TrimSpace(strings.ToLower(str))
		if str == "" {
			continue
		}
		found = true
		if !strings.Contains(title, str) {
			return false
		}
	}
	return found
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
