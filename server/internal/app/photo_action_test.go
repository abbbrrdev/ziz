package app

import (
	"context"
	"github.com/rauan/ziz/internal/calendar"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/mobileapi"
	"github.com/rauan/ziz/internal/pending"
	"github.com/rauan/ziz/internal/photo"
	"github.com/rauan/ziz/internal/photoaction"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPhotoActionPendingBeforeDecision(t *testing.T) {
	for _, tc := range []struct {
		name              string
		c                 photoaction.Classification
		events, reminders int
	}{
		{"event", photoaction.Classification{Kind: photoaction.Event, Confidence: .9, Fields: photoaction.Fields{Title: "Концерт", StartsAt: "2099-12-01 19:00"}}, 1, 1},
		{"schedule", photoaction.Classification{Kind: photoaction.Schedule, Confidence: .9, Fields: photoaction.Fields{Events: []photoaction.EventFields{{Title: "Встреча", StartsAt: "2099-12-01 19:00"}, {Title: "Лекция", StartsAt: "2099-12-02 19:00"}}}}, 2, 2},
		{"fine", photoaction.Classification{Kind: photoaction.Fine, Confidence: .9, Fields: photoaction.Fields{DueAt: "2099-12-10", Payee: "Штраф", Total: 1000}}, 0, 1},
		{"invoice", photoaction.Classification{Kind: photoaction.Invoice, Confidence: .9, Fields: photoaction.Fields{DueAt: "2099-12-10", Payee: "Счёт", Total: 1000}}, 0, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, r, rich, actions, _, _ := newPhotoTestApp(t)
			var err error
			a.pending, err = pending.Open(t.TempDir(), testKey)
			if err != nil {
				t.Fatal(err)
			}
			a.calendar, err = calendar.NewService(t.TempDir(), testKey, a.cfg.Location, nil, nil)
			if err != nil {
				t.Fatal(err)
			}
			a.cfg.PhotoActions = true
			a.confirm = newConfirmManager(a, rich)
			m := newPhotoManager(a, r, nil, rich, &fakePhotoClassifier{})
			const owner = "wa:7701"
			m.handlePhotoAction(context.Background(), owner, nil, "ru", tc.c)
			act, err := actions.ResolveNumber(owner, "", "", "1")
			if err != nil {
				t.Fatalf("no confirmation: %v", err)
			}
			p, ok := a.pending.FindByBatch(act.BatchID)
			if !ok || p.Kind != "photo_action" || p.Decision != "" {
				t.Fatalf("pending=%+v, found=%v", p, ok)
			}
			provider, _ := a.calendar.Provider(owner)
			list := func() int {
				events, err := provider.List(context.Background(), time.Now(), time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC))
				if err != nil {
					t.Fatal(err)
				}
				return len(events)
			}
			if list() != 0 || len(a.store.PendingReminders(owner)) != 0 {
				t.Fatal("proposal performed an action before confirmation")
			}
			result := a.resolveAction(context.Background(), act)
			if got := list(); got != tc.events {
				t.Fatalf("events=%d, result=%s", got, result)
			}
			if got := len(a.store.PendingReminders(owner)); got != tc.reminders {
				t.Fatalf("reminders=%d, result=%s", got, result)
			}
			a.resolveAction(context.Background(), act)
			if list() != tc.events || len(a.store.PendingReminders(owner)) != tc.reminders {
				t.Fatal("replay duplicated the action")
			}
		})
	}
}

func TestPhotoActionRepliesWithoutSideEffects(t *testing.T) {
	for _, tc := range []struct {
		name string
		c    photoaction.Classification
		want string
	}{
		{"private bill", photoaction.Classification{Kind: photoaction.Bill, Confidence: .9, Fields: photoaction.Fields{Total: 5000}}, "С кем разделить?"},
		{"foreign", photoaction.Classification{Kind: photoaction.Foreign, Confidence: .9, Fields: photoaction.Fields{Translation: "Перевод", Recommendations: []string{"Совет"}}}, "Перевод\nСовет"},
		{"uncertain", photoaction.Classification{Kind: photoaction.Event, Confidence: .3, Fields: photoaction.Fields{Title: "Не создавать"}}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			a, r, rich, _, _, wa := newPhotoTestApp(t)
			m := newPhotoManager(a, r, nil, rich, &fakePhotoClassifier{})
			m.actionClassifier = photoaction.New(&stubLLM{text: "Перевод\nСовет"})
			m.handlePhotoAction(context.Background(), "wa:7701", nil, "ru", tc.c)
			if len(wa.sent) != 1 || (tc.want != "" && !strings.Contains(wa.sent[0], tc.want)) || len(wa.polls) != 0 || len(a.store.PendingReminders("wa:7701")) != 0 {
				t.Fatalf("sent=%v polls=%v", wa.sent, wa.polls)
			}
			if tc.name == "uncertain" && strings.Contains(wa.sent[0], "Не создавать") {
				t.Fatalf("uncertain result acted upon: %v", wa.sent)
			}
		})
	}
}

func TestPhotoActionDisabledFallsBack(t *testing.T) {
	for _, mode := range []string{"flag", "skill", "caption"} {
		t.Run(mode, func(t *testing.T) {
			a, r, rich, _, _, _ := newPhotoTestApp(t)
			a.cfg.Photos = true
			a.cfg.PhotoActions = mode != "flag"
			if mode == "skill" {
				skills, err := mobileapi.OpenSkillsStore(t.TempDir(), testKey)
				if err != nil {
					t.Fatal(err)
				}
				a.mobile = &mobileState{skills: skills}
				if _, err = skills.SetEnabled("wa:7701", "photo-actions", false, a.mobileSkillDefs("wa:7701")); err != nil {
					t.Fatal(err)
				}
			}
			legacy := &fakePhotoClassifier{result: photo.Classification{Kind: photo.Unknown}}
			m := newPhotoManager(a, r, nil, rich, legacy)
			m.actionClassifier = photoaction.New(nil)
			caption := ""
			if mode == "caption" {
				caption = "объясни подробно"
			}
			m.Incoming(context.Background(), "wa:7701", photoFixture(t), "image/png", caption)
			if legacy.calls != 1 {
				t.Fatalf("legacy classifier calls=%d", legacy.calls)
			}
		})
	}
}

func TestPhotoActionRejectAndIncompleteDate(t *testing.T) {
	a, r, rich, actions, _, wa := newPhotoTestApp(t)
	var err error
	a.pending, err = pending.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	a.calendar, err = calendar.NewService(t.TempDir(), testKey, a.cfg.Location, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	a.cfg.PhotoActions = true
	a.confirm = newConfirmManager(a, rich)
	m := newPhotoManager(a, r, nil, rich, &fakePhotoClassifier{})
	const owner = "wa:7701"
	m.handlePhotoAction(context.Background(), owner, nil, "ru", photoaction.Classification{Kind: photoaction.Event, Confidence: .9, Fields: photoaction.Fields{Title: "Концерт", StartsAt: "2099-12-01"}})
	if len(wa.sent) != 1 || !strings.Contains(wa.sent[0], "дату и время") {
		t.Fatalf("reply=%v", wa.sent)
	}
	if _, err := actions.ResolveNumber(owner, "", "", "1"); err == nil {
		t.Fatal("incomplete event proposed a confirmation")
	}
	m.handlePhotoAction(context.Background(), owner, nil, "ru", photoaction.Classification{Kind: photoaction.Event, Confidence: .9, Fields: photoaction.Fields{Title: "Концерт", StartsAt: "2099-12-01 19:00"}})
	act, err := actions.ResolveNumber(owner, "", "", "2")
	if err != nil {
		t.Fatal(err)
	}
	a.resolveAction(context.Background(), act)
	provider, _ := a.calendar.Provider(owner)
	events, err := provider.List(context.Background(), time.Now(), time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC))
	if err != nil {
		t.Fatal(err)
	}
	if len(events) != 0 || len(a.store.PendingReminders(owner)) != 0 {
		t.Fatal("rejected event created side effects")
	}
}

func TestPhotoActionGroupBillUsesExistingCard(t *testing.T) {
	a, r, _, actions, _, _ := newPhotoTestApp(t)
	gs, err := group.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	a.cfg.Groups, a.cfg.GroupMaxDay, a.groups = "live", 100, gs
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	gm := newGroupManager(a, &dispatcher{ctx: ctx, a: a, wg: &sync.WaitGroup{}})
	ch := &fakeGroupChannel{}
	gm.AddChannel("whatsapp", ch)
	m := newPhotoManager(a, router{groups: gm}, gm, newRichManager(a, r, gm), &fakePhotoClassifier{})
	msg := group.Message{Channel: "whatsapp", GroupID: "wag:1", Author: group.Author{ID: "wa:2", Name: "Аня"}}
	m.handlePhotoAction(ctx, "wag:1", &msg, "ru", photoaction.Classification{Kind: photoaction.Bill, Confidence: .9, Fields: photoaction.Fields{Total: 4500, Items: []photoaction.Item{{Name: "пицца", Price: 4500}}}})
	if _, ok := gs.ActiveBill("wag:1"); ok {
		t.Fatal("bill created before choice")
	}
	act, err := actions.ResolveNumber("wag:1", "wag:1", "wa:2", "2")
	if err != nil {
		t.Fatal(err)
	}
	msg.Text = act.Payload
	if !m.HandleGroup(ctx, msg) {
		t.Fatal("group bill choice was not handled")
	}
	if _, ok := gs.ActiveBill("wag:1"); !ok {
		t.Fatal("existing bill card did not create a bill")
	}
}

func TestPhotoActionGroupCaption(t *testing.T) {
	msg := &group.Message{AddressedToZiz: true}
	for _, caption := range []string{"Ziz, сделай", "@ziz_bot что это", "Зиз, добавь"} {
		if got := actionGroupCaption(msg, caption); !genericPhotoCaption(got) {
			t.Errorf("caption %q reduced to %q", caption, got)
		}
	}
}

func TestPhotoActionClarificationCreatesOnlyConfirmation(t *testing.T) {
	a, r, rich, actions, _, wa := newPhotoTestApp(t)
	var err error
	a.pending, err = pending.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	a.cfg.PhotoActions = true
	a.confirm = newConfirmManager(a, rich)
	m := newPhotoManager(a, r, nil, rich, &fakePhotoClassifier{})
	const owner = "wa:7701"
	m.handlePhotoAction(context.Background(), owner, nil, "ru", photoaction.Classification{Kind: photoaction.Event, Confidence: .9, Fields: photoaction.Fields{Title: "Концерт"}})
	if len(wa.sent) != 1 {
		t.Fatalf("missing question: %v", wa.sent)
	}
	if !m.HandlePersonal(context.Background(), owner, "2099-12-01 19:00") {
		t.Fatal("date reply not handled")
	}
	act, err := actions.ResolveNumber(owner, "", "", "1")
	if err != nil {
		t.Fatalf("confirmation missing: %v", err)
	}
	p, ok := a.pending.FindByBatch(act.BatchID)
	if !ok || p.Kind != "photo_action" || p.Decision != "" {
		t.Fatalf("pending=%+v", p)
	}
	if len(a.store.PendingReminders(owner)) != 0 {
		t.Fatal("side effect before confirmation")
	}
}
