package app

import (
	"context"
	"strings"

	"errors"
	"github.com/rauan/ziz/internal/pending"
	"github.com/rauan/ziz/internal/photoaction"
	"testing"
	"time"
)

func TestPhotoClarificationNaturalDate(t *testing.T) {
	loc, err := time.LoadLocation("Asia/Almaty")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, loc)
	tests := []struct{ raw, original, want string }{
		{"15 декабря в 7 вечера", "", "2026-12-15 19:00"},
		{"завтра в 19:00", "", "2026-11-30 19:00"},
		{"в эту субботу", "19:30", "2026-12-05 19:30"},
		{"15.12 19:30", "", "2026-12-15 19:30"},
		{"15.11 19:30", "", "2027-11-15 19:30"},
		{"29.02 19:30", "", "2028-02-29 19:30"},
		{"2027-05-15 19:00", "", "2027-05-15 19:00"},
	}
	for _, tt := range tests {
		t.Run(tt.raw, func(t *testing.T) {
			got, e := parsePhotoClarification(tt.raw, tt.original, now)
			if e != nil || got.Format("2006-01-02 15:04") != tt.want {
				t.Fatalf("got %v, err %v; want %s", got, e, tt.want)
			}
		})
	}
}

func TestPhotoClarificationRejectsMissingAndInvalid(t *testing.T) {
	now := time.Date(2026, 11, 29, 12, 0, 0, 0, time.UTC)
	if _, e := parsePhotoClarification("в эту субботу", "", now); !errors.Is(e, errPhotoDateTimeMissing) {
		t.Fatalf("missing time: %v", e)
	}
	for _, raw := range []string{"привет", "31.02 19:00", "15.12 25:00", "2020-01-01 19:00", "завтра в 19:00 оплати"} {
		if got, e := parsePhotoClarification(raw, "", now); e == nil {
			t.Errorf("%q accepted: %v", raw, got)
		}
	}
}

func TestPhotoClarificationNaturalReplyCreatesCard(t *testing.T) {
	a, r, rich, actions, _, _ := newPhotoTestApp(t)
	var err error
	a.pending, err = pending.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	a.cfg.PhotoActions = true
	a.confirm = newConfirmManager(a, rich)
	m := newPhotoManager(a, r, nil, rich, &fakePhotoClassifier{})
	loc, _ := time.LoadLocation("Asia/Almaty")
	m.now = func() time.Time { return time.Date(2026, 11, 29, 12, 0, 0, 0, loc) }
	const owner = "wa:7701"
	m.handlePhotoAction(context.Background(), owner, nil, "ru", photoaction.Classification{Kind: photoaction.Event, Confidence: .9, Fields: photoaction.Fields{Title: "Концерт"}})
	if m.HandlePersonal(context.Background(), owner, "привет") {
		t.Fatal("greeting consumed as date")
	}
	if !m.HandlePersonal(context.Background(), owner, "15 декабря в 7 вечера") {
		t.Fatal("date not consumed")
	}
	act, err := actions.ResolveNumber(owner, "", "", "1")
	if err != nil {
		t.Fatalf("missing confirmation: %v", err)
	}
	p, ok := a.pending.FindByBatch(act.BatchID)
	if !ok || p.Kind != "photo_action" || !strings.Contains(string(p.Args), "2026-12-15 19:00") {
		t.Fatalf("wrong pending: %+v", p)
	}
}
