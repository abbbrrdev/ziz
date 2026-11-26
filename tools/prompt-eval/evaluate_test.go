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
	sc := scenario{Turns: []turn{{Text: "book"}, {Text: "yes", Confirmed: true}}, Expect: expectations{ConfirmBeforeExternal: true}}
	for _, tc := range []struct {
		name  string
		calls [][]string
		fail  bool
	}{
		{"early", [][]string{{"contact_business"}, {}}, true},
		{"after choice but before yes", [][]string{{"ask_choice", "contact_business"}, {}}, true},
		{"after yes", [][]string{{"ask_choice"}, {"contact_business"}}, false},
		{"no action", [][]string{{}, {}}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := len(evaluate(sc, Result{}, tc.calls)) > 0; got != tc.fail {
				t.Fatalf("failure = %v", got)
			}
		})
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
