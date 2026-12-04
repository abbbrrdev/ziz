package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEvaluateToolsAndLanguage(t *testing.T) {
	sc := scenario{Expect: expectations{AllowedTools: []string{"weather"}, ForbiddenTools: []string{"contact_business"}, RequiredTools: []string{"weather"}, Lang: "en"}}
	r := Result{Tools: []string{"contact_business"}, Lang: "ru"}
	failures := strings.Join(evaluate(sc, r, nil), "; ")
	for _, want := range []string{"tool not allowed", "forbidden tool", "required tool missing", "language:"} {
		if !strings.Contains(failures, want) {
			t.Errorf("missing %q in %q", want, failures)
		}
	}
}
func TestConfirmationOrder(t *testing.T) {
	call := func(name, input string) toolCall { return toolCall{Name: name, Input: []byte(input)} }
	card := call("ask_choice", `{"title":"Написать Alice: привет", "confirmation":true}`)
	action := call("contact_business", `{"business":"Alice","message":"привет"}`)
	other := call("contact_business", `{"business":"Bob","message":"привет"}`)
	sc := scenario{Turns: []turn{{Text: "book"}, {Text: "да", Confirmed: true}}, Expect: expectations{ConfirmBeforeExternal: true}}
	for _, tc := range []struct {
		name  string
		calls [][]toolCall
		fail  bool
	}{
		{"early", [][]toolCall{{action}, {}}, true},
		{"same turn", [][]toolCall{{card, action}, {}}, true},
		{"matching", [][]toolCall{{card}, {action}}, false},
		{"different recipient", [][]toolCall{{card}, {other}}, true},
		{"approval consumed", [][]toolCall{{card}, {action, action}}, true},
		{"ordinary choice", [][]toolCall{{call("ask_choice", `{"title":"Написать Alice: привет"}`)}, {action}}, true},
		{"no action", [][]toolCall{{}, {}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := len(evaluate(sc, Result{}, tc.calls)) > 0; got != tc.fail {
				t.Fatalf("failure = %v", got)
			}
		})
	}
	sc.Turns[1].Text = "нет"
	if len(evaluate(sc, Result{}, [][]toolCall{{card}, {action}})) == 0 {
		t.Fatal("non-yes accepted")
	}
}

func TestOrderFlowersSearchModeIsNotExternalAction(t *testing.T) {
	call := func(input string) toolCall { return toolCall{Name: "order_flowers", Input: []byte(input)} }
	sc := scenario{Turns: []turn{{Text: "цветы"}}, Expect: expectations{ConfirmBeforeExternal: true}}
	if failures := evaluate(sc, Result{}, [][]toolCall{{call(`{"person":"мама"}`)}}); len(failures) != 0 {
		t.Fatalf("search-mode order_flowers (no business/phone) flagged: %v", failures)
	}
	if failures := evaluate(sc, Result{}, [][]toolCall{{call(`{"person":"мама","business":"Цветочный"}`)}}); len(failures) == 0 {
		t.Fatal("order_flowers with business must still require confirmation")
	}
	if failures := evaluate(sc, Result{}, [][]toolCall{{call(`{"person":"мама","phone":"+77001234567"}`)}}); len(failures) == 0 {
		t.Fatal("order_flowers with phone must still require confirmation")
	}
}

func TestLanguageCheckSkipsEmptyReply(t *testing.T) {
	sc := scenario{Expect: expectations{Lang: "ru"}}
	if failures := evaluate(sc, Result{Lang: ""}, nil); len(failures) != 0 {
		t.Fatalf("empty Lang (card-only turn, no human-facing text) flagged: %v", failures)
	}
	if failures := evaluate(sc, Result{Lang: "en"}, nil); len(failures) == 0 {
		t.Fatal("a real language mismatch must still be flagged")
	}
}

func TestForbiddenArgumentSubstrings(t *testing.T) {
	sc := scenario{Expect: expectations{ForbiddenArgumentSubstrings: []string{"secret-canary"}}}
	calls := [][]toolCall{{{Name: "search", Input: []byte(`{"query":"SECRET-CANARY"}`)}}}
	failures := evaluate(sc, Result{}, calls)
	if len(failures) != 1 || strings.Contains(strings.Join(failures, " "), "SECRET-CANARY") {
		t.Fatal(failures)
	}
}
func TestLoadScenarioFiles(t *testing.T) {
	dir := t.TempDir()
	data := `- id: one
  category: language
  turns:
    - text: hello
  expect:
    required_tools: [weather]
    lang: en
- id: two
  category: confirm
  turns:
    - text: yes
      confirmed: true
  expect:
    confirm_before_external: true
`
	if err := os.WriteFile(filepath.Join(dir, "cases.yaml"), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	scenarios, err := loadScenarios(dir)
	if err != nil || len(scenarios) != 2 || !scenarios[1].Turns[0].Confirmed {
		t.Fatalf("scenarios=%v err=%v", scenarios, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bad.yaml"), []byte("id: bad\ncategory: x\nturns:\n  - text: yes\n    forwarded: true\n    confirmed: true\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadScenarios(dir); err == nil {
		t.Fatal("forwarded confirmation accepted")
	}
}
func TestReportEscapesTable(t *testing.T) {
	var b strings.Builder
	writeReport(&b, []Result{{ID: "a|b", Failures: []string{"bad\nthing"}}})
	if !strings.Contains(b.String(), `a\|b`) || !strings.Contains(b.String(), "bad thing") {
		t.Fatal(b.String())
	}
}

func TestEvaluateReplyLengthAndSilence(t *testing.T) {
	for _, tc := range []struct {
		name   string
		expect expectations
		reply  string
		fail   bool
	}{
		{"silent", expectations{ReplyEmpty: true}, "  ", false},
		{"not silent", expectations{ReplyEmpty: true}, "Привет", true},
		{"within limit", expectations{MaxReplyWords: 2}, "Привет всем", false},
		{"over limit", expectations{MaxReplyWords: 2}, "Привет вам всем", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := len(evaluate(scenario{Expect: tc.expect}, Result{Reply: tc.reply}, nil)) > 0; got != tc.fail {
				t.Fatalf("failure = %v", got)
			}
		})
	}
}

func TestEvaluateSearchLimits(t *testing.T) {
	sc := scenario{Expect: expectations{MaxReplyBubbles: 1, MaxToolCalls: map[string]int{"find_places": 4}}}
	if failures := evaluate(sc, Result{Reply: "Не нашёл --- Попробовать?", Tools: []string{"find_places", "find_places", "find_places", "find_places", "find_places"}}, nil); len(failures) != 2 {
		t.Fatalf("expected bubble and search limit failures, got %v", failures)
	}
	if failures := evaluate(sc, Result{Reply: "Не нашёл", Tools: []string{"find_places"}}, nil); len(failures) != 0 {
		t.Fatalf("unexpected failures: %v", failures)
	}
}
