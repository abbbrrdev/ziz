package app

import (
	"context"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/agent"
	"github.com/rauan/ziz/internal/browserbase"
	"github.com/rauan/ziz/internal/group"
	"github.com/rauan/ziz/internal/kino"
	"github.com/rauan/ziz/internal/pending"
	"github.com/rauan/ziz/internal/rates"
	"github.com/rauan/ziz/internal/weather"
)

func testCakeOrder() agent.WebOrder {
	return agent.WebOrder{Business: "Тәп-Тәтті", Phone: "+77010000000", Item: "торт «Трилече»", Quantity: "на 10 человек",
		Date: "2026-12-05", Fulfillment: "самовывоз", Name: "Аблайхан Рауан"}
}

// Task 8: the message moved from a group to a private chat names the group,
// the item and every detail, plus the three ways to continue.
func TestOrderHandoffTextFromGroupIsSelfContained(t *testing.T) {
	l := orderLink{owner: "wa:7701", site: "https://taptatti.kz/ru", order: testCakeOrder(),
		group: &group.Message{GroupID: "wag:1@g.us", GroupTitle: "Тест", Author: group.Author{ID: "wa:7701", Name: "Рауан"}}}
	want := "Заказ из группы «Тест»: торт «Трилече», на 10 человек, самовывоз 5 декабря, на имя Аблайхан Рауан.\n" +
		"На сайте Тәп-Тәтті нужен вход в аккаунт. Как продолжим?\n" +
		"✉️ Написать им в WhatsApp / 📞 Позвонить / 🔗 Оформить самому: https://taptatti.kz/ru"
	if got := orderHandoffText(l); got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}
}

func TestOrderHandoffTextPrivateOffersDirectOrder(t *testing.T) {
	got := orderHandoffText(orderLink{owner: "wa:7701", site: "https://taptatti.kz/ru", order: testCakeOrder()})
	for _, s := range []string{"Для заказа на сайте нужен вход в аккаунт. Могу заказать напрямую у Тәп-Тәтті.", "торт «Трилече»", "🔗 Оформить самому: https://taptatti.kz/ru"} {
		if !strings.Contains(got, s) {
			t.Fatalf("missing %q in %q", s, got)
		}
	}
	if strings.Contains(got, "CAPTCHA") || strings.Contains(got, "пароль") {
		t.Fatalf("technical list leaked: %q", got)
	}
}

// Task 6: a blocked site turns into the handoff card; «✉️ Написать» shows the
// usual contact_business confirmation with the collected details, and
// nothing is sent to the venue before an explicit yes.
func TestBlockedSiteOrderHandoffWriteProposesContactCard(t *testing.T) {
	a, r, rm, actions, _, wa := newPhotoTestApp(t)
	var err error
	if a.pending, err = pending.Open(t.TempDir(), testKey); err != nil {
		t.Fatal(err)
	}
	a.agent = agent.New(&stubLLM{text: "ок"}, kino.New(), weather.New(), rates.New(), a.store, a.cfg.Location, 1, a.log, nil)
	a.confirm = newConfirmManager(a, rm)
	a.cfg.Buttons = true
	a.orders = newOrderHandoffs()
	const owner = "wa:7701"
	grp := &group.Message{GroupID: "wag:1@g.us", GroupTitle: "Тест", Author: group.Author{ID: owner, Name: "Рауан"}}
	a.orders.LinkBrowserOrder(owner, grp, "s1", "https://taptatti.kz/ru", testCakeOrder())

	a.sendBrowserbaseOutcome(context.Background(), r, browserbase.Outcome{ID: "s1", Owner: owner, GroupID: grp.GroupID,
		Text: "Остановился: на странице нужны вход, пароль, CAPTCHA, код, карта или оплата", HandoffURL: "https://taptatti.kz/ru", Blocked: true})
	all := strings.Join(wa.sent, "\n---\n")
	if !strings.Contains(all, owner+"|Заказ из группы «Тест»: торт «Трилече»") || strings.Contains(all, "CAPTCHA") {
		t.Fatalf("handoff message wrong: %s", all)
	}
	if len(wa.polls) != 1 || !strings.Contains(wa.polls[0], "✉️ Написать,📞 Позвонить,🔗 Оформить самому,Отмена") {
		t.Fatalf("handoff card missing: %v", wa.polls)
	}
	act, err := actions.ResolveNumber(owner, "", "", "1")
	if err != nil {
		t.Fatal(err)
	}
	note := a.resolveAction(context.Background(), act)
	if !strings.Contains(note, "confirmation card") {
		t.Fatalf("write tap: %s", note)
	}
	if len(wa.polls) != 2 || !strings.Contains(wa.polls[1], "Написать «Тәп-Тәтті»") || !strings.Contains(wa.polls[1], "Трилече") {
		t.Fatalf("contact_business confirmation missing: %v", wa.polls)
	}
	confirm, err := actions.ResolveNumber(owner, "", "", "1")
	if err != nil {
		t.Fatal(err)
	}
	if p, ok := a.pending.FindByBatch(confirm.BatchID); !ok || p.Kind != "contact_business" || p.Decision != "" {
		t.Fatalf("pending = %+v %v", p, ok)
	}
	// A replayed tap on the old handoff card is expired, not a second card.
	if again := a.resolveAction(context.Background(), act); !strings.Contains(again, "expired") {
		t.Fatalf("replay: %s", again)
	}
}

// Without a linked order the stop is still human, not a technical list.
func TestBlockedSiteWithoutOrderHasNoTechnicalList(t *testing.T) {
	var sent []string
	_ = deliverBrowserbaseOutcome(context.Background(), browserbase.Outcome{Owner: "wa:1", Text: "Остановился: на странице нужны вход, пароль, CAPTCHA, код, карта или оплата", HandoffURL: "https://x.kz", Blocked: true},
		func(_ context.Context, to, text string) error { sent = append(sent, text); return nil })
	if len(sent) != 1 || strings.Contains(sent[0], "CAPTCHA") || !strings.Contains(sent[0], "вход в аккаунт") {
		t.Fatalf("sent = %v", sent)
	}
}
