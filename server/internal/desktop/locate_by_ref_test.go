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
	target, ok := a.LocateByRef(context.Background(), hands, AskRequest{App: "Mail"}, "кнопка Отправить внизу письма")
	if !ok {
		t.Fatal("expected a match")
	}
	if target.X != 540 || target.Y != 715 { // center of the second element's bounds, no scaling requested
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

// On a display wider than the screenshot's own cap (a 14"/16" MacBook with a
// notch, ~1470pt logical width vs a ≤1280px screenshot) bounds must scale
// down to the screenshot's own pixel space — задача 45, the arrow landed in
// the wrong place on Retina before this scaling existed.
func TestLocateByRefScalesBoundsToScreenshotPixels(t *testing.T) {
	env := `{"version":"2.6","ok":true,"command":"snapshot","data":{"app":"Mail","snapshot_id":"s1","ref_count":1,"complete":true,"tree":{"role":"window","name":"Mail","children":[` +
		`{"role":"button","name":"кнопка Отправить письмо","ref_id":"@s1:e1","bounds":{"x":1000,"y":500,"width":80,"height":30}}` +
		`]}}}`
	hands := &fakeDeskHands{envelopes: map[string][]string{"snapshot": {env}}}
	a := &Asker{}
	req := AskRequest{App: "Mail", Width: 1280, Height: 800, ScreenWidth: 1470, ScreenHeight: 918.75}
	target, ok := a.LocateByRef(context.Background(), hands, req, "кнопка Отправить письмо")
	if !ok {
		t.Fatal("expected a match")
	}
	var cx, cy float64 = 1040, 515 // center of bounds{x:1000,y:500,w:80,h:30}
	wantX := int(cx * 1280 / 1470.0)
	wantY := int(cy * 800 / 918.75)
	if target.X != wantX || target.Y != wantY {
		t.Fatalf("target = %+v, want scaled to (%d,%d)", target, wantX, wantY)
	}
}

func TestLocateByRefNoMatchReturnsFalse(t *testing.T) {
	env := `{"version":"2.6","ok":true,"command":"snapshot","data":{"app":"Mail","snapshot_id":"s1","ref_count":1,"complete":true,"tree":{"role":"window","name":"Mail","children":[` +
		`{"role":"button","name":"Настройки","ref_id":"@s1:e1","bounds":{"x":10,"y":10,"width":40,"height":20}}` +
		`]}}}`
	hands := &fakeDeskHands{envelopes: map[string][]string{"snapshot": {env}}}
	a := &Asker{}
	if _, ok := a.LocateByRef(context.Background(), hands, AskRequest{App: "Mail"}, "совершенно другая цель"); ok {
		t.Fatal("expected no match")
	}
}

func TestLocateByRefEmptyTreeReturnsFalse(t *testing.T) {
	env := `{"version":"0","ok":false,"command":"snapshot","error":{"code":"INTERNAL","message":"no agent-desktop"}}`
	hands := &fakeDeskHands{envelopes: map[string][]string{"snapshot": {env}}}
	a := &Asker{}
	if _, ok := a.LocateByRef(context.Background(), hands, AskRequest{App: "Mail"}, "что угодно"); ok {
		t.Fatal("expected no match when agent-desktop is unavailable")
	}
}
