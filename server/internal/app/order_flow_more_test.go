package app

import (
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/browserbase"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/orderflow"
)

func (e *orderFlowEnv) begin(t *testing.T, chat string, grp *group.Message) orderflow.Order {
	t.Helper()
	branches, city, err := e.a.agent.ChainBranches(e.d.ctx, chat, "Тәп-Тәтті", []string{"TapTatti"})
	if err != nil || len(branches) != 3 {
		t.Fatalf("branches = %+v, %v", branches, err)
	}
	author, name := chat, ""
	if grp != nil {
		author, name = grp.Author.ID, grp.Author.Name
	}
	o := orderflow.Order{Chat: chat, Author: author, AuthorName: name, Business: "Тәп-Тәтті", City: city, Branches: branches,
		Item: "торт «Трилече»", Date: "2026-12-05", Time: "18:00", Fulfillment: "самовывоз", Name: "Рауан"}
	if grp != nil {
		o.Channel, o.GroupTitle = grp.Channel, grp.GroupTitle
	}
	if err := e.a.orderFlow.BeginOrder(e.d.ctx, grp, o); err != nil {
		t.Fatal(err)
	}
	return e.a.orderFlow.store.Active(chat)[0]
}

func (e *orderFlowEnv) wasSent(prefix string) []string {
	var out []string
	for _, s := range e.wa.sent {
		if strings.HasPrefix(s, prefix) {
			out = append(out, s)
		}
	}
	return out
}

func authorGroup() *group.Message {
	return &group.Message{Channel: "whatsapp", GroupID: ofGroup, GroupTitle: "Днюха Ани", Author: group.Author{ID: ofAuthor, Name: "Рауан"}}
}

// Prepayment: Ziz forwards the venue's words and the amount, pays nothing;
// «оплатил» goes back to the venue as a polite note.
func TestOrderFlowPrepaymentPrivateNeverPays(t *testing.T) {
	e := newOrderFlowEnv(t)
	e.begin(t, ofAuthor, nil)
	e.tap(t, ofAuthor, "", "", "1") // Сарайшык 5, WhatsApp
	if !strings.Contains(strings.Join(e.wa.sent, "\n"), "✉️ Пишу в WhatsApp +77011112233") {
		t.Fatalf("send card text: %v", e.wa.sent)
	}
	e.tap(t, ofAuthor, "", "", "1") // Да
	venue := "wa:" + ofTestTo + "|"
	if len(e.wasSent(venue)) != 1 {
		t.Fatalf("venue: %v", e.wa.sent)
	}
	e.venue("Здравствуйте, нужна предоплата 5000 тг на Kaspi Gold +7 701 555 55 55 (Айгуль)")
	last := e.wa.sent[len(e.wa.sent)-1]
	for _, s := range []string{ofAuthor + "|Тәп-Тәтті просит предоплату 5 000 ₸", "Kaspi Gold +7 701 555 55 55", "Я не плачу"} {
		if !strings.Contains(last, s) {
			t.Fatalf("prepayment message lacks %q: %s", s, last)
		}
	}
	e.a.incoming(e.d, e.r, ofAuthor, "что там с заказом?")
	if last := e.wa.sent[len(e.wa.sent)-1]; !strings.Contains(last, "просят предоплату 5 000 ₸") || !strings.Contains(last, "я не плачу") {
		t.Fatalf("status on prepayment: %s", last)
	}
	e.a.incoming(e.d, e.r, ofAuthor, "оплатил")
	if got := e.wasSent(venue); len(got) != 2 || !strings.Contains(got[1], "Предоплату оплатили") {
		t.Fatalf("paid note to venue: %v", got)
	}
}

// A phone asked by the venue for a group order is asked in the author's DM,
// the group only hears that it was asked privately.
func TestOrderFlowPersonalQuestionGoesToDM(t *testing.T) {
	e := newOrderFlowEnv(t)
	e.begin(t, ofGroup, authorGroup())
	e.tap(t, ofGroup, ofGroup, ofAuthor, "1")
	e.tap(t, ofGroup, ofGroup, ofAuthor, "1")
	e.venue("Оставьте, пожалуйста, номер телефона для связи?")
	dm := e.wasSent(ofAuthor + "|")
	if len(dm) != 1 || !strings.Contains(dm[0], "по заказу из «Днюха Ани»") || !strings.Contains(dm[0], "в группу их не пишу") {
		t.Fatalf("DM: %v", dm)
	}
	if got := e.lastReply(); !strings.Contains(got, "спросил Рауан в личке") {
		t.Fatalf("group note: %s", got)
	}
	e.groupSays(ofAuthor, "Рауан", "+7 701 000 00 01")
	if len(e.wasSent("wa:"+ofTestTo+"|")) != 1 {
		t.Fatal("a phone written in the group must not be forwarded as the private answer")
	}
	e.a.incoming(e.d, e.r, ofAuthor, "+7 701 000 00 01")
	if got := e.wasSent("wa:" + ofTestTo + "|"); len(got) != 2 || !strings.HasSuffix(got[1], "+7 701 000 00 01") {
		t.Fatalf("phone to venue: %v", got)
	}
	if got := e.lastReply(); !strings.Contains(got, "Рауан ответил Тәп-Тәтті в личке") {
		t.Fatalf("group ack: %s", got)
	}
}

// Silence: one reminder to the venue after 30 min, then after 60 more the
// group hears it and gets «📞 Позвонить / Другая точка / Подождать».
func TestOrderFlowSilentVenueRemindThenOfferCall(t *testing.T) {
	e := newOrderFlowEnv(t)
	e.begin(t, ofGroup, authorGroup())
	e.tap(t, ofGroup, ofGroup, ofAuthor, "1")
	e.tap(t, ofGroup, ofGroup, ofAuthor, "1")
	venue := "wa:" + ofTestTo + "|"
	e.clock = e.clock.Add(29 * time.Minute)
	e.a.orderFlow.tick(e.d.ctx)
	if len(e.wasSent(venue)) != 1 {
		t.Fatal("no reminder before 30 min")
	}
	e.clock = e.clock.Add(time.Minute)
	e.a.orderFlow.tick(e.d.ctx)
	if got := e.wasSent(venue); len(got) != 2 || !strings.Contains(got[1], "Напомню про заказ") {
		t.Fatalf("reminder: %v", got)
	}
	e.groupSays(ofOther, "Аня", "что там с тортом?")
	if got := e.lastReply(); !strings.Contains(got, "с 16:10, написали 2 раза") {
		t.Fatalf("status after reminder: %s", got)
	}
	e.clock = e.clock.Add(59 * time.Minute)
	e.a.orderFlow.tick(e.d.ctx)
	before := e.replies()
	e.clock = e.clock.Add(time.Minute)
	e.a.orderFlow.tick(e.d.ctx)
	if e.replies() == before || !strings.Contains(e.lastReply(), "Тәп-Тәтті молчат с 16:10 (написали 2 раза)") || !strings.Contains(e.lastReply(), "Позвонить") {
		t.Fatalf("escalation: %s", e.lastReply())
	}
	e.a.orderFlow.tick(e.d.ctx)
	if got := e.wasSent(venue); len(got) != 2 {
		t.Fatalf("no more messages to the venue: %v", got)
	}
	e.groupSays(ofOther, "Аня", "как там торт?")
	if got := e.lastReply(); !strings.Contains(got, "Могу позвонить") {
		t.Fatalf("status when silent: %s", got)
	}
	e.tap(t, ofGroup, ofGroup, ofAuthor, "1") // 📞 Позвонить
	if got := e.replies(); !strings.Contains(got, "📞 Звоню по +77011112233") || !strings.Contains(got, "Позвонить «Тәп-Тәтті»") {
		t.Fatalf("call card: %s", got)
	}
}

// A refusal closes the venue chat and offers the remaining branches.
func TestOrderFlowDeclinedOffersOtherBranches(t *testing.T) {
	e := newOrderFlowEnv(t)
	e.begin(t, ofGroup, authorGroup())
	e.tap(t, ofGroup, ofGroup, ofAuthor, "1")
	e.tap(t, ofGroup, ofGroup, ofAuthor, "1")
	e.venue("К сожалению, на 5 декабря не сможем")
	all := e.replies()
	if !strings.Contains(all, "Тәп-Тәтті не смогут: «К сожалению, на 5 декабря не сможем».") || !strings.Contains(all, "2 точки — с какой забираете?") {
		t.Fatalf("decline: %s", all)
	}
	if len(e.a.outreach.Active(ofGroup)) != 0 {
		t.Fatal("declined chat must be closed")
	}
}

// Telegram group: the same status answer without Ziz's name, while the
// venue's question is open; unrelated chat stays with the model.
func TestOrderFlowTelegramGroupStatus(t *testing.T) {
	e := newOrderFlowEnv(t)
	o, err := e.a.orderFlow.store.Create(orderflow.Order{Chat: "tgg:9", Author: "tg:1", AuthorName: "Рауан", Channel: "telegram", Business: "Тәп-Тәтті",
		Item: "торт «Трилече»", Status: orderflow.Question, Question: "Какую начинку?"})
	if err != nil || o.ID == "" {
		t.Fatal(err)
	}
	if !e.a.orderFlow.chatMessage(e.d.ctx, "tgg:9", "tg:2", "что там с тортом?", false) {
		t.Fatal("status query not caught in smart mode")
	}
	if got := e.lastReply(); !strings.Contains(got, "Тәп-Тәтті спросили: «Какую начинку?» — что ответить?") {
		t.Fatalf("status: %s", got)
	}
	if e.a.orderFlow.chatMessage(e.d.ctx, "tgg:9", "tg:2", "кто идёт в кино?", false) {
		t.Fatal("unrelated message must go on to the model")
	}
}

// A site that needs a login no longer hands the order to the person: the
// branch list appears in the same group, nothing goes to the author's DM.
func TestOrderFlowBlockedSiteShowsBranchesInGroup(t *testing.T) {
	e := newOrderFlowEnv(t)
	e.a.orders = newOrderHandoffs()
	grp := authorGroup()
	e.a.orders.LinkBrowserOrder(ofAuthor, grp, "s1", "https://taptatti.kz/ru", testCakeOrder())
	e.a.sendBrowserbaseOutcome(e.d.ctx, e.r, browserbase.Outcome{ID: "s1", Owner: ofAuthor, GroupID: ofGroup,
		Text: "Остановился: на странице нужны вход, пароль, CAPTCHA, код, карта или оплата", HandoffURL: "https://taptatti.kz/ru", Blocked: true})
	all := e.replies()
	if !strings.Contains(all, "без входа не заказать — оформлю напрямую") || !strings.Contains(all, "3 точки — с какой забираете?") {
		t.Fatalf("group: %s", all)
	}
	if dm := e.wasSent(ofAuthor + "|"); len(dm) != 0 || strings.Contains(all, "Оформить самому") {
		t.Fatalf("handed off to the person: %v", dm)
	}
}
