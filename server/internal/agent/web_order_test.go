package agent

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/group"
)

func TestCheckOrderHours(t *testing.T) {
	cases := []struct {
		hours, at   string
		wantClosed  string
		wantUnknown bool
	}{
		{"10:00–22:00", "23:00", "В 23:00 они закрыты (работают до 22:00). Выбрать другое время?", false},
		{"10:00–22:00", "08:30", "В 08:30 они ещё закрыты (открываются в 10:00). Выбрать другое время?", false},
		{"10:00–22:00", "15:00", "", false},
		{"Mo-Su 09:00-21:00", "20:59", "", false},
		{"18:00–02:00", "01:00", "", false},
		{"10:00–14:00, 15:00–22:00", "14:30", "В 14:30 они закрыты (часы работы: 10:00–14:00, 15:00–22:00). Выбрать другое время?", false},
		{"круглосуточно", "03:00", "", false},
		{"сегодня выходной", "12:00", "В 12:00 они закрыты (сегодня выходной). Выбрать другое время?", false},
		{"", "23:00", "", true},
		{"по записи", "23:00", "", true},
		{"10:00–22:00", "", "", false},
	}
	for _, c := range cases {
		closed, unknown := checkOrderHours(c.hours, c.at)
		if closed != c.wantClosed || unknown != c.wantUnknown {
			t.Errorf("checkOrderHours(%q, %q) = %q, %v; want %q, %v", c.hours, c.at, closed, unknown, c.wantClosed, c.wantUnknown)
		}
	}
}

type fakeOrderLinker struct {
	session, site string
	grp           *group.Message
	order         WebOrder
}

func (f *fakeOrderLinker) LinkBrowserOrder(_ string, grp *group.Message, sessionID, site string, order WebOrder) {
	f.session, f.site, f.grp, f.order = sessionID, site, grp, order
}

// An order outside the venue's hours never starts the browser.
func TestWebTaskOrderOutsideHoursAsksForAnotherTime(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	f := &fakeBrowser{}
	a.SetBrowser(f)
	in := `{"instruction":"закажи торт","site":"taptatti.kz","order":{"business":"Тәп-Тәтті","item":"торт «Трилече»","date":"2026-12-05","time":"23:00","hours":"10:00–22:00"}}`
	got := a.runTool(context.Background(), toolCtx{handle: "tg:1"}, claude.Block{Type: "tool_use", ID: "w", Name: "web_task", Input: json.RawMessage(in)})
	if f.instruction != "" {
		t.Fatalf("browser started for a closed venue: %+v", f)
	}
	if !strings.Contains(got.Content, "В 23:00 они закрыты (работают до 22:00). Выбрать другое время?") {
		t.Fatalf("closed answer missing: %s", got.Content)
	}
}

// Unknown hours: the order goes on, with a warning, and is linked to the
// session for the login fallback.
func TestWebTaskOrderUnknownHoursWarnsAndLinks(t *testing.T) {
	a, _ := newTestAgent(t, &scriptedLLM{})
	f := &fakeBrowser{}
	a.SetBrowser(f)
	l := &fakeOrderLinker{}
	a.SetOrderLinker(l)
	in := `{"instruction":"закажи торт","site":"taptatti.kz","order":{"business":"Тәп-Тәтті","phone":"+77010000000","item":"торт «Трилече»","quantity":"на 10 человек","date":"2026-12-05","time":"15:00","fulfillment":"самовывоз","name":"Аблайхан Рауан"}}`
	grp := &group.Message{GroupID: "wag:1@g.us", GroupTitle: "Тест", Author: group.Author{ID: "wa:1", Name: "Рауан"}}
	got := a.runTool(context.Background(), toolCtx{handle: "wag:1@g.us", group: grp, author: grp.Author}, claude.Block{Type: "tool_use", ID: "w", Name: "web_task", Input: json.RawMessage(in)})
	if got.IsError || f.instruction == "" {
		t.Fatalf("browser not started: %+v", got)
	}
	if !strings.Contains(got.Content, hoursUnknownNote) {
		t.Fatalf("unknown-hours warning missing: %s", got.Content)
	}
	if l.session != "session-1" || l.site != "https://taptatti.kz" || l.grp == nil || l.order.Item != "торт «Трилече»" {
		t.Fatalf("order not linked: %+v", l)
	}
	if d := l.order.Details(); d != "торт «Трилече», на 10 человек, самовывоз 5 декабря в 15:00, на имя Аблайхан Рауан" {
		t.Fatalf("Details() = %q", d)
	}
}

func TestContactBusinessClosedVenueBlocksCard(t *testing.T) {
	in := json.RawMessage(`{"business":"Тәп-Тәтті","phone":"+77010000000","purpose":"торт","message":"Здравствуйте","time":"23:00","hours":"10:00–22:00"}`)
	if _, err := contactBusinessSummary(context.Background(), nil, toolCtx{}, in); err == nil || !strings.Contains(err.Error(), "работают до 22:00") {
		t.Fatalf("closed venue must block the card: %v", err)
	}
	in = json.RawMessage(`{"business":"Тәп-Тәтті","phone":"+77010000000","purpose":"торт","message":"Здравствуйте","time":"15:00"}`)
	s, err := contactBusinessSummary(context.Background(), nil, toolCtx{}, in)
	if err != nil || !strings.Contains(s, hoursUnknownNote) {
		t.Fatalf("unknown hours must warn on the card: %q %v", s, err)
	}
}

// The unknown-hours warning must not push a call card over the length limit.
func TestCallBusinessHoursWarningDoesNotHitLengthLimit(t *testing.T) {
	short := json.RawMessage(`{"business":"Cafe","phone":"+77010000002","purpose":"торт","on_behalf_of":"Рауан","time":"15:00"}`)
	if s, err := callBusinessSummary(context.Background(), nil, toolCtx{}, short); err != nil || !strings.HasSuffix(s, "("+hoursUnknownNote+")") {
		t.Fatalf("short summary=%q err=%v", s, err)
	}
	purpose := strings.Repeat("т", 70)
	in := json.RawMessage(`{"business":"Test Cafe","phone":"+77010000002","purpose":"` + purpose + `","on_behalf_of":"Рауан","time":"15:00"}`)
	s, err := callBusinessSummary(context.Background(), nil, toolCtx{}, in)
	if err != nil || len([]rune(s)) > confirmSummaryMaxRunes {
		t.Fatalf("summary=%q err=%v", s, err)
	}
	// The handoff's call purpose fits the card for the real cake order.
	o := WebOrder{Business: "Тәп-Тәтті", Phone: "+77010000000", Item: "торт «Трилече»", Quantity: "на 10 человек", Date: "2026-12-05", Time: "15:00", Fulfillment: "самовывоз", Name: "Аблайхан Рауан"}
	raw, _ := json.Marshal(map[string]string{"business": o.Business, "phone": o.Phone, "purpose": o.CallPurpose(), "on_behalf_of": o.Name})
	if _, err := callBusinessSummary(context.Background(), nil, toolCtx{}, raw); err != nil {
		t.Fatalf("handoff call card too long: %v", err)
	}
}
