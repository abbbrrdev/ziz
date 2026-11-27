package app

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/outreach"
	"github.com/rauan/ziz/internal/rfq"
	"github.com/rauan/ziz/internal/task"
)

func setupRFQManager(t *testing.T) (*app, *task.Store, *rfq.Store, *dispatcher, *fakeSender, *rfqManager) {
	t.Helper()
	a, _, tasks, d, _ := newTaskTestApp(t, &taskScriptedLLM{})
	qstore, err := rfq.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	wa := &fakeSender{}
	out, err := outreach.Open(t.TempDir(), wa, outreach.ModeTest, "+77713061616", 15*time.Minute, testKey)
	if err != nil {
		t.Fatal(err)
	}
	a.rfqs, a.outreach = qstore, out
	m := newRFQManager(a, d, router{}, nil, nil)
	a.rfqManager = m
	return a, tasks, qstore, d, wa, m
}

func createRFQWithThreads(t *testing.T, tasks *task.Store, qstore *rfq.Store, out *outreach.Service) rfq.RFQ {
	t.Helper()
	tk, err := tasks.CreateRFQ("tg:1", "банкет", nil)
	if err != nil {
		t.Fatal(err)
	}
	r, err := qstore.Create("tg:1", rfq.Brief{Date: "2026-11-14", Time: "19:00", People: 15}, []rfq.Venue{
		{Name: "Первый ресторан", WhatsApp: "+77011112233"},
		{Name: "Второй ресторан", WhatsApp: "+77022223344"},
	}, time.Now().Add(3*time.Hour), tk.ID)
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range r.Venues {
		th, err := out.StartRFQ(context.Background(), r.Owner, v.Name, v.WhatsApp, "банкет", "Здравствуйте", v.Number)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := qstore.SetVenueContact(r.ID, v.ID, "whatsapp", th.ID, ""); err != nil {
			t.Fatal(err)
		}
	}
	got, err := qstore.Get("tg:1", r.ID)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestRFQChooseBooksSelectedAndDeclinesOthers(t *testing.T) {
	a, tasks, qstore, _, wa, m := setupRFQManager(t)
	r := createRFQWithThreads(t, tasks, qstore, a.outreach)
	chosen, err := m.Choose(context.Background(), "tg:1", r.ID, "1")
	if err != nil || chosen.Status != rfq.StatusChosen {
		t.Fatalf("choose=%+v err=%v", chosen, err)
	}
	got := wa.snapshot()
	var book, decline bool
	for _, line := range got {
		book = book || strings.Contains(line, "Пожалуйста, подтвердите бронь")
		decline = decline || strings.Contains(line, "Выбрали другое место")
	}
	if !book || !decline {
		t.Fatalf("messages do not book one and decline the other: %v", got)
	}
	active := a.outreach.Active("tg:1")
	if len(active) != 1 || active[0].Business != "Первый ресторан" {
		t.Fatalf("active threads = %+v", active)
	}
}

func TestIncomingRFQRepliesAreComparedAfterAllAnswers(t *testing.T) {
	a, tasks, qstore, d, _, _ := setupRFQManager(t)
	r := createRFQWithThreads(t, tasks, qstore, a.outreach)
	a.incoming(d, router{}, "wa:77713061616@s.whatsapp.net", "1: На субботу есть, депозит 50 тыс, меню 12 тыс на человека", "+77713061616")
	a.incoming(d, router{}, "wa:77713061616@s.whatsapp.net", "2: На субботу нет мест", "+77713061616")
	got, err := qstore.Get("tg:1", r.ID)
	if err != nil || got.Status != rfq.StatusCompared || len(got.Quotes) != 2 {
		t.Fatalf("rfq=%+v err=%v", got, err)
	}
	if sent := d.out.(*fakeSender).snapshot(); len(sent) != 1 || !strings.Contains(sent[0], "Сравнил предложения") {
		t.Fatalf("comparison = %v", sent)
	}
}

func TestVenueOpenNow(t *testing.T) {
	now := time.Date(2026, 11, 12, 14, 0, 0, 0, time.Local)
	if !venueOpenNow("10:00–23:00", now) || venueOpenNow("10:00–23:00", now.Add(-6*time.Hour)) || venueOpenNow("круглосуточно", now) {
		t.Fatal("working-hours gate is unsafe")
	}
}
