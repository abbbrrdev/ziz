package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/livecalls"
)

var liveCallInput = json.RawMessage(`{"business":"Арай","business_phone":"+77001234567","booking":{"date":"2099-01-01","time":"19:30","people":4,"name":"Алия","phone":"+77007654321","phone_consent":false}}`)

func TestLiveCallRequiresPendingConfirmation(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	if _, ok := a.toolIndex["live_call_business"]; ok {
		t.Fatal("tool offered while disabled")
	}
	a.EnableLiveCalls()
	gate := &fakeConfirmGate{}
	a.SetConfirmGate(gate)
	calls := 0
	a.SetLiveCallStarter(func(_ context.Context, owner string, r livecalls.CallRequest) (string, error) {
		calls++
		if owner != "tg:1" || r.Booking.Phone != "" {
			t.Fatalf("unexpected replay: %q %+v", owner, r.Booking)
		}
		return "started", nil
	})
	tc := toolCtx{handle: "tg:1", now: time.Now(), userText: "Позвони в ресторан Арай +77001234567"}
	if _, err := runLiveCall(context.Background(), a, tc, liveCallInput); err != nil {
		t.Fatal(err)
	}
	if calls != 0 || len(gate.calls) != 1 {
		t.Fatalf("calls=%d cards=%d", calls, len(gate.calls))
	}
	card := gate.calls[0]
	if card.kind != "live_call_business" || !strings.Contains(card.summary, "19:30") || !strings.Contains(card.summary, "+77001234567") {
		t.Fatalf("incomplete card: %+v", card)
	}
	if strings.Contains(string(card.args), "+77007654321") {
		t.Fatal("unapproved phone persisted")
	}
	if _, err := a.RunConfirmedTool(context.Background(), card.kind, "tg:1", "", card.args); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Fatalf("calls after approval = %d", calls)
	}
}

func TestLiveCallRejectsUnverifiedAndDisabled(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	a.EnableLiveCalls()
	gate := &fakeConfirmGate{}
	a.SetConfirmGate(gate)
	tc := toolCtx{handle: "tg:1", now: time.Now(), userText: "Позвони другу +77001234567"}
	if _, err := runLiveCall(context.Background(), a, tc, liveCallInput); err == nil {
		t.Fatal("private recipient accepted")
	}
	tc.userText = "Позвони в ресторан Арай +77001234567"
	tc.automation = true
	if _, err := runLiveCall(context.Background(), a, tc, liveCallInput); err == nil {
		t.Fatal("automation accepted")
	}
	tc.automation = false
	a.SetSkillGate(func(_, _ string) bool { return false })
	if _, err := runLiveCall(context.Background(), a, tc, liveCallInput); err == nil {
		t.Fatal("disabled skill accepted")
	}
	if len(gate.calls) != 0 {
		t.Fatal("unexpected confirmation card")
	}
}
