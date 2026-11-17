package desktop

import (
	"context"
	"testing"
)

func TestLocateByRefUsesSnapshotBounds(t *testing.T) {
	env := `{"version":"2.6","ok":true,"command":"snapshot","data":{"app":"Mail","snapshot_id":"s1","ref_count":1,"complete":true,"tree":{"role":"window","name":"Mail","children":[` +
		`{"role":"button","name":"Отменить","ref_id":"@s1:e1","bounds":{"x":10,"y":10,"width":40,"height":20}},` +
		`{"role":"button","name":"кнопка Отправить письмо","ref_id":"@s1:e2","bounds":{"x":500,"y":700,"width":80,"height":30}}` +
		`]}}}`
	hands := &fakeDeskHands{envelopes: map[string][]string{"snapshot": {env}}}
	a := &Asker{}
	target, ok := a.LocateByRef(context.Background(), hands, "Mail", "кнопка Отправить внизу письма")
	if !ok {
		t.Fatal("expected a match")
	}
	if target.X != 540 || target.Y != 715 { // center of the second element's bounds
		t.Fatalf("target = %+v, want center of the Отправить button", target)
	}
	if len(hands.jobs) != 1 || hands.jobs[0].Command != "snapshot" {
		t.Fatalf("jobs = %+v", hands.jobs)
	}
	for _, arg := range hands.jobs[0].Args {
		if arg == "--include-bounds" {
			return
		}
	}
	t.Error("snapshot request must ask for --include-bounds")
}

func TestLocateByRefNoMatchReturnsFalse(t *testing.T) {
	env := `{"version":"2.6","ok":true,"command":"snapshot","data":{"app":"Mail","snapshot_id":"s1","ref_count":1,"complete":true,"tree":{"role":"window","name":"Mail","children":[` +
		`{"role":"button","name":"Настройки","ref_id":"@s1:e1","bounds":{"x":10,"y":10,"width":40,"height":20}}` +
		`]}}}`
	hands := &fakeDeskHands{envelopes: map[string][]string{"snapshot": {env}}}
	a := &Asker{}
	if _, ok := a.LocateByRef(context.Background(), hands, "Mail", "совершенно другая цель"); ok {
		t.Fatal("expected no match")
	}
}

func TestLocateByRefEmptyTreeReturnsFalse(t *testing.T) {
	env := `{"version":"0","ok":false,"command":"snapshot","error":{"code":"INTERNAL","message":"no agent-desktop"}}`
	hands := &fakeDeskHands{envelopes: map[string][]string{"snapshot": {env}}}
	a := &Asker{}
	if _, ok := a.LocateByRef(context.Background(), hands, "Mail", "что угодно"); ok {
		t.Fatal("expected no match when agent-desktop is unavailable")
	}
}
