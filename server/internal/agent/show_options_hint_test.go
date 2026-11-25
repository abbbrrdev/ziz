package agent

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/kino"
)

// A 3-session fixture from internal/kino's own client_test.go shape — good
// enough here since this test only cares about runKinoSessions' own hint,
// not kino.Client's parsing (already covered there).
const twoSessionsJSON = `[{"result":{"data":{"json":{"sessions":[
 {"session":{"id":1,"session_id":7003727,"adult":1500,"hour":"10","minutes":"20"},
  "cinema":{"id":823,"name":"Chaplin"},"hall":{"name":"Зал 8"}},
 {"session":{"id":2,"session_id":7003728,"adult":1800,"hour":"12","minutes":"25"},
  "cinema":{"id":823,"name":"Chaplin"},"hall":{"name":"Зал 11"}}
],"available_dates":[]}}}}]`

const oneSessionJSON = `[{"result":{"data":{"json":{"sessions":[
 {"session":{"id":1,"session_id":7003727,"adult":1500,"hour":"10","minutes":"20"},
  "cinema":{"id":823,"name":"Chaplin"},"hall":{"name":"Зал 8"}}
],"available_dates":[]}}}}]`

// TestKinoSessionsHintsShowOptions is the regression test for the bug where
// the model listed sessions as text instead of calling show_options: the
// tool result now carries a "hint" whenever there are 2+ options to choose
// from, and none when there's only one (nothing to choose between).
func TestKinoSessionsHintsShowOptions(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(twoSessionsJSON))
	}))
	defer srv.Close()
	a.kino = &kino.Client{BaseURL: srv.URL, HTTP: srv.Client()}

	tc := toolCtx{handle: "u1", city: kino.CityAstana, now: time.Date(2026, 11, 4, 0, 0, 0, 0, a.loc)}
	in, _ := json.Marshal(map[string]any{"movie_id": 12047, "date": "2026-11-04"})
	out, err := runKinoSessions(context.Background(), a, tc, in)
	if err != nil {
		t.Fatal(err)
	}
	res := out.(map[string]any)
	if hint, _ := res["hint"].(string); !strings.Contains(hint, "show_options") {
		t.Fatalf("2 sessions must hint show_options, got %#v", res)
	}

	srvOne := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(oneSessionJSON))
	}))
	defer srvOne.Close()
	a.kino = &kino.Client{BaseURL: srvOne.URL, HTTP: srvOne.Client()}

	out, err = runKinoSessions(context.Background(), a, tc, in)
	if err != nil {
		t.Fatal(err)
	}
	res = out.(map[string]any)
	if _, ok := res["hint"]; ok {
		t.Fatalf("a single session has nothing to choose — must not hint show_options, got %#v", res)
	}
}

// TestPersonaPutsShowOptionsRuleAheadOfLengthRule is the second regression
// check from the same bug: the show_options rule must be read by the model
// before the "1–3 sentences" length rule, or the model tends to prioritize
// brevity and answer with a short text question instead of calling the tool.
// Both rules live in core.md (persona.go's "core" — always the first thing
// in the static prompt, before any skill module).
func TestPersonaPutsShowOptionsRuleAheadOfLengthRule(t *testing.T) {
	ruleAt := strings.Index(core, "show_options")
	lengthRuleAt := strings.Index(core, "1–3 sentences")
	if ruleAt < 0 {
		t.Fatal("core must mention show_options")
	}
	if lengthRuleAt < 0 {
		t.Fatal("core must still state the 1–3 sentence length rule")
	}
	if ruleAt >= lengthRuleAt {
		t.Fatalf("show_options rule (at %d) must come before the length rule (at %d)", ruleAt, lengthRuleAt)
	}
	if !strings.Contains(core, "never list them as plain text") {
		t.Fatal("the show_options rule should read as a hard requirement (never ...), not a soft suggestion")
	}
}
