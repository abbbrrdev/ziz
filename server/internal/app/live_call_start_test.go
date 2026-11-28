package app

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/speech"
	"github.com/rauan/ziz/internal/voice"
)

type fakeFilteredDial struct{ calls, invites int }

func (f *fakeFilteredDial) StartFiltered(ctx context.Context, req voice.FilteredRequest, done func(voice.Result)) (string, error) {
	f.calls++
	if err := req.BeforeDial(); err != nil {
		done(voice.Result{Status: "failed"})
		return "", nil
	}
	f.invites++
	if req.Progress != nil {
		req.Progress("connected")
	}
	done(voice.Result{Status: "confirmed"})
	return "test", nil
}

func TestFilteredCallPreflightAndProgress(t *testing.T) {
	a, _, _ := newConfirmTestApp(t, &scriptedLLM{}, &fakeSender{})
	a.cfg.LiveCalls = true
	a.cfg.Calls, a.cfg.Outreach = "test", "test"
	a.cfg.OutreachTestTo = "+77001234567"
	a.cfg.CallsUserMaxDay = 1
	loc, _ := time.LoadLocation("Asia/Almaty")
	a.clock = func() time.Time { return time.Date(2027, 1, 1, 12, 0, 0, 0, loc) }
	a.speech = speech.New("test", "test")
	a.agent.EnableLiveCalls()
	fake, status := &fakeFilteredDial{}, &fakeLiveCallStatus{}
	a.wireFilteredCalls(context.Background(), fake, newLiveCallProgress(status))
	args := json.RawMessage(`{"business":"Арай","business_phone":"+77001112233","booking":{"date":"2027-01-02","time":"19:30","people":4,"name":"Алия"}}`)
	if fake.calls != 0 {
		t.Fatal("call before confirmation")
	}
	if _, err := a.agent.RunConfirmedTool(context.Background(), "live_call_business", "tg:42", "", args); err != nil {
		t.Fatal(err)
	}
	if fake.invites != 1 || status.sends != 1 || len(status.edits) != 2 || !strings.Contains(status.edits[1], "Забронировано") {
		t.Fatalf("calls=%+v status=%+v", fake, status)
	}
	if _, err := a.agent.RunConfirmedTool(context.Background(), "live_call_business", "tg:42", "", args); err != nil {
		t.Fatal(err)
	}
	if fake.invites != 1 {
		t.Fatal("quota allowed second invite")
	}
	a.clock = func() time.Time { return time.Date(2027, 1, 2, 22, 0, 0, 0, loc) }
	if _, err := a.agent.RunConfirmedTool(context.Background(), "live_call_business", "tg:42", "", args); err == nil {
		t.Fatal("quiet hours allowed")
	}
	if fake.calls != 2 {
		t.Fatalf("unexpected SIP attempt in quiet hours: %d", fake.calls)
	}
}

func TestFilteredCallMissingTestNumberFailsClosed(t *testing.T) {
	a, _, _ := newConfirmTestApp(t, &scriptedLLM{}, &fakeSender{})
	a.cfg.LiveCalls = true
	a.cfg.Calls, a.cfg.Outreach = "live", "test"
	loc, _ := time.LoadLocation("Asia/Almaty")
	a.clock = func() time.Time { return time.Date(2027, 1, 1, 12, 0, 0, 0, loc) }
	a.agent.EnableLiveCalls()
	fake := &fakeFilteredDial{}
	a.wireFilteredCalls(context.Background(), fake, newLiveCallProgress(&fakeLiveCallStatus{}))
	_, err := a.agent.RunConfirmedTool(context.Background(), "live_call_business", "tg:42", "", json.RawMessage(`{"business":"A","business_phone":"+77001112233","booking":{}}`))
	if err == nil || errors.Is(err, context.Canceled) || fake.calls != 0 {
		t.Fatal("test route was not enforced")
	}
}
