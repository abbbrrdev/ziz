package app

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/action"
	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/claude"
	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/orderflow"
	"github.com/rauan/ziz/internal/outreach"
	"github.com/rauan/ziz/internal/pending"
	"github.com/rauan/ziz/internal/places"
	"github.com/rauan/ziz/internal/rates"
	"github.com/rauan/ziz/internal/store"
	"github.com/rauan/ziz/internal/weather"
)

// fakeDirectory is the places directory: four branches of the chain under
// two spellings, a duplicate and an unrelated bakery.
type fakeDirectory struct{ queries []string }

func (f *fakeDirectory) Source() string { return "2GIS" }
func (f *fakeDirectory) Search(_ context.Context, q string, _, _ float64, _, _ int, _ time.Time) ([]places.Place, error) {
	f.queries = append(f.queries, q)
	return []places.Place{
		{ID: "1", Name: "Тәп-Тәтті", Address: "Сарайшык 5", WhatsApp: "+77011112233", Hours: "10:00–21:00"},
		{ID: "2", Name: "TapTatti", Address: "Мангилик Ел 20", Phones: []string{"+77022223344"}, Hours: "09:00–22:00"},
		{ID: "3", Name: "Тәп-Тәтті", Address: "Кабанбай батыра 11", Phones: []string{"+77033334455"}, Hours: "10:00–17:00"},
		{ID: "4", Name: "Тәп-Тәтті", Address: "Сарайшык 5"},
		{ID: "5", Name: "Тортик", Address: "Кенесары 1", Phones: []string{"+77000000000"}},
	}, nil
}

const (
	ofGroup  = "wag:1@g.us"
	ofAuthor = "wa:+77010000001"
	ofOther  = "wa:+77010000002"
	ofTestTo = "+77713061616"
)

type orderFlowEnv struct {
	a     *app
	d     *dispatcher
	r     router
	m     *groupManager
	gch   *fakeGroupChannel
	wa    *fakePollChannel
	llm   *scriptedLLM
	clock time.Time
}

func newOrderFlowEnv(t *testing.T) *orderFlowEnv {
	t.Helper()
	loc, _ := time.LoadLocation("Asia/Almaty")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	st, err := store.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	actions, err := action.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	pend, err := pending.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	gs, err := group.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	env := &orderFlowEnv{clock: time.Date(2026, 12, 4, 16, 10, 0, 0, loc), llm: &scriptedLLM{}}
	cfg := &config.Config{Location: loc, Groups: "live", GroupAllow: map[string]bool{ofGroup: true, "tgg:9": true}, GroupMaxDay: 100,
		AllowedHandles: map[string]bool{ofAuthor: true, ofOther: true}, SecretKey: testKey, DataDir: t.TempDir()}
	a := &app{cfg: cfg, log: log, store: st, actions: actions, pending: pend, groups: gs}
	a.clock = func() time.Time { return env.clock }
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	d := &dispatcher{ctx: ctx, a: a, queues: map[string]chan dispatchMsg{}, wg: &sync.WaitGroup{}}
	m := newGroupManager(a, d)
	a.groupManager = m
	gch := &fakeGroupChannel{}
	m.AddChannel("whatsapp", gch)
	m.AddChannel("telegram", gch)
	wa := &fakePollChannel{}
	r := router{plugins: []Channel{wa}, groups: m}
	d.out = r
	svc, err := outreach.Open(t.TempDir(), r, outreach.ModeTest, ofTestTo, 15*time.Minute, testKey)
	if err != nil {
		t.Fatal(err)
	}
	a.outreach = svc
	ag := agent.New(env.llm, kino.New(), weather.New(), rates.New(), st, loc, 1, log, nil)
	ag.SetOutreach(svc)
	ag.SetPlaces(&fakeDirectory{})
	ag.SetGroupActions(m)
	a.agent = ag
	a.confirm = newConfirmManager(a, newRichManager(a, r, m))
	ag.SetConfirmGate(a.confirm)
	ost, err := orderflow.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	ost.SetClock(func() time.Time { return env.clock })
	a.orderFlow = &orderFlowManager{a: a, r: r, store: ost}
	ag.SetOrderFlow(a.orderFlow)
	env.a, env.d, env.r, env.m, env.gch, env.wa = a, d, r, m, gch, wa
	return env
}

func (e *orderFlowEnv) groupSays(author, name, text string) {
	e.m.processGroupMessage(e.d.ctx, group.Message{Channel: "whatsapp", GroupID: ofGroup, GroupTitle: "Днюха Ани",
		Author: group.Author{ID: author, Name: name}, Text: text})
}

func (e *orderFlowEnv) replies() string { r, _ := e.gch.snapshot(); return strings.Join(r, "\n---\n") }
func (e *orderFlowEnv) lastReply() string {
	r, _ := e.gch.snapshot()
	if len(r) == 0 {
		return ""
	}
	return r[len(r)-1]
}

func (e *orderFlowEnv) venue(text string) { e.a.incoming(e.d, e.r, "wa:"+ofTestTo, text) }

func (e *orderFlowEnv) tap(t *testing.T, owner, grp, author, n string) string {
	t.Helper()
	act, err := e.a.actions.ResolveNumber(owner, grp, author, n)
	if err != nil {
		t.Fatalf("resolve %s by %s: %v", n, author, err)
	}
	return e.a.resolveAction(e.d.ctx, act)
}

func orderToolCall(args string) *claude.Response {
	return &claude.Response{StopReason: "tool_use", Content: []claude.Block{{Type: "tool_use", ID: "t1", Name: "order_branches", Input: json.RawMessage(args)}}}
}

func endTurn(text string) *claude.Response {
	return &claude.Response{StopReason: "end_turn", Content: []claude.Block{{Type: "text", Text: text}}}
}

const cakeArgs = `{"business":"Тәп-Тәтті","aliases":["TapTatti"],"item":"торт «Трилече»","quantity":"на 10 человек","date":"2026-12-05","time":"18:00","fulfillment":"самовывоз","name":"Рауан"}`

// The whole group story: branches → author picks → hours ok → one card →
// «Да» → WhatsApp to the venue → venue's question → author's answer →
// confirmation → the result, calendar/reminder note and status in the group.
func TestOrderFlowGroupEndToEnd(t *testing.T) {
	e := newOrderFlowEnv(t)
	e.llm.resps = []*claude.Response{orderToolCall(cakeArgs), endTurn("")}
	if _, err := e.a.agent.HandleGroup(e.d.ctx, group.Message{Channel: "whatsapp", GroupID: ofGroup, GroupTitle: "Днюха Ани",
		Author: group.Author{ID: ofAuthor, Name: "Рауан"}, Text: "Ziz, закажи Трилече в Тәп-Тәтті на завтра 18:00, сайт просит вход", AddressedToZiz: true}); err != nil {
		t.Fatal(err)
	}
	list := e.replies()
	for _, s := range []string{"У Тәп-Тәтті в Астане 3 точки — с какой забираете?", "Сарайшык 5", "Мангилик Ел 20", "Кабанбай батыра 11"} {
		if !strings.Contains(list, s) {
			t.Fatalf("branch list lacks %q:\n%s", s, list)
		}
	}
	if strings.Contains(list, "Тортик") {
		t.Fatal("another bakery leaked into the chain")
	}
	if _, err := e.a.actions.ResolveNumber(ofGroup, ofGroup, ofOther, "1"); err == nil {
		t.Fatal("another member must not choose the branch")
	}
	// Kabanbay closes at 17:00 — the order time 18:00 is outside.
	e.tap(t, ofGroup, ofGroup, ofAuthor, "3")
	if got := e.lastReply(); !strings.Contains(got, "Рауан, в 18:00 они закрыты (работают до 17:00)") {
		t.Fatalf("closed branch: %s", got)
	}
	e.groupSays(ofAuthor, "Рауан", "давайте в 16:30")
	all := e.replies()
	if !strings.Contains(all, "📍 Тәп-Тәтті, Кабанбай батыра 11") || !strings.Contains(all, "✉️ Пишу в WhatsApp +77033334455") ||
		!strings.Contains(all, "самовывоз 5 декабря в 16:30") || !strings.Contains(all, "Отправить это сообщение в WhatsApp «Тәп-Тәтті, Кабанбай") {
		t.Fatalf("send card wrong:\n%s", all)
	}
	if len(e.wa.sent) != 0 {
		t.Fatalf("nothing goes to the venue before «Да»: %v", e.wa.sent)
	}
	if _, err := e.a.actions.ResolveNumber(ofGroup, ofGroup, ofOther, "1"); err == nil {
		t.Fatal("only the author confirms")
	}
	if note := e.tap(t, ofGroup, ofGroup, ofAuthor, "1"); !strings.Contains(note, "went to Тәп-Тәтті") {
		t.Fatalf("confirm: %s", note)
	}
	if len(e.wa.sent) != 1 || !strings.HasPrefix(e.wa.sent[0], "wa:"+ofTestTo+"|🧪 ТЕСТ") || !strings.Contains(e.wa.sent[0], "Трилече") {
		t.Fatalf("venue message: %v", e.wa.sent)
	}
	e.groupSays(ofOther, "Аня", "что там с тортом?")
	if got := e.lastReply(); !strings.Contains(got, "Ждём ответа Тәп-Тәтті с 16:10, написали 1 раз") {
		t.Fatalf("status while waiting: %s", got)
	}

	e.venue("Здравствуйте! Какую надпись сделать на торте?")
	if got := e.lastReply(); !strings.Contains(got, "Рауан, Тәп-Тәтті спрашивают: «Здравствуйте! Какую надпись сделать на торте?»") {
		t.Fatalf("question not forwarded to the group: %s", got)
	}
	e.groupSays(ofOther, "Аня", "Ziz, что там с тортом?")
	if got := e.lastReply(); !strings.Contains(got, "спросили") || !strings.Contains(got, "что ответить?") {
		t.Fatalf("status on question: %s", got)
	}
	e.groupSays(ofOther, "Аня", "С днём рождения!")
	if len(e.wa.sent) != 1 {
		t.Fatal("only the author answers the venue")
	}
	e.groupSays(ofAuthor, "Рауан", "С днём рождения, Аня!")
	if len(e.wa.sent) != 2 || e.wa.sent[1] != "wa:"+ofTestTo+"|С днём рождения, Аня!" {
		t.Fatalf("answer to venue: %v", e.wa.sent)
	}
	if got := e.lastReply(); !strings.Contains(got, "Передал Тәп-Тәтті") {
		t.Fatalf("ack: %s", got)
	}

	e.venue("Хорошо, принято, будет готов")
	got := e.lastReply()
	if !strings.Contains(got, "✅ Тәп-Тәтті подтвердили: торт «Трилече», самовывоз 5.12 в 16:30, Кабанбай батыра 11") {
		t.Fatalf("confirmation: %s", got)
	}
	if !strings.Contains(got, "напоминание в день самовывоза") {
		t.Fatalf("reminder note: %s", got)
	}
	if rem := e.a.store.PendingReminders(ofAuthor); len(rem) != 1 || !strings.Contains(rem[0].Text, "Кабанбай батыра 11") {
		t.Fatalf("reminder for the author: %+v", rem)
	}
	e.groupSays(ofOther, "Аня", "ну что, торт подтвердили?")
	if got := e.lastReply(); !strings.HasPrefix(strings.TrimPrefix(got, "|"), "✅") {
		t.Fatalf("status after confirmation: %s", got)
	}
	if len(e.a.outreach.Active(ofGroup)) != 0 {
		t.Fatal("venue chat must be closed")
	}
}
