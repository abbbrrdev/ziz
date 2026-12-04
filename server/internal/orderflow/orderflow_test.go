package orderflow

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/places"
)

var testKey = bytes.Repeat([]byte{7}, 32)

func TestChainKeyMatchesKazakhRussianAndLatinSpellings(t *testing.T) {
	want := ChainKey("Тәп-Тәтті")
	for _, s := range []string{"TapTatti", "Тап-Татти", "tap tatti", "ТАП ТАТТИ"} {
		if got := ChainKey(s); got != want {
			t.Fatalf("ChainKey(%q) = %q, want %q", s, got, want)
		}
	}
	if !SameChain("Тәп-Тәтті, кондитерская", "TapTatti") || SameChain("Тортик", "Тәп-Тәтті") {
		t.Fatal("SameChain mismatch")
	}
}

func TestBranchesFiltersChainDedupesAndPrefersWhatsApp(t *testing.T) {
	found := []places.Place{
		{ID: "1", Name: "Тәп-Тәтті", Address: "Сарайшык 5", Phones: []string{"8 717 200 00 00"}, WhatsApp: "+7 701 111 22 33", Hours: "10:00–21:00"},
		{ID: "2", Name: "TapTatti", Address: "Мангилик Ел 20", Phones: []string{"+7 702 000 00 00"}},
		{ID: "3", Name: "Тәп-Тәтті", Address: "Сарайшык 5"},
		{ID: "4", Name: "Другая кондитерская", Address: "Кенесары 1", Phones: []string{"+7 700 000 00 00"}},
	}
	got := Branches(found, "Тәп-Тәтті", "TapTatti")
	if len(got) != 2 || got[0].Phone != "+77011112233" || !got[0].WhatsApp || got[1].Phone != "+77020000000" || got[1].WhatsApp {
		t.Fatalf("branches = %+v", got)
	}
	text := BranchesText("Тәп-Тәтті", "Астана", got)
	for _, s := range []string{"У Тәп-Тәтті в Астане 2 точки:", "1) Сарайшык 5 · 10:00–21:00 · +77011112233", "2) Мангилик Ел 20", "С какой забираете?"} {
		if !strings.Contains(text, s) {
			t.Fatalf("missing %q in %q", s, text)
		}
	}
}

func TestClassifyVenueReplies(t *testing.T) {
	cases := map[string]ReplyKind{
		"Здравствуйте! Да, принято, будет готов к 18:00":     ReplyConfirmed,
		"Хорошо, оформили заказ":                             ReplyConfirmed,
		"Какую надпись сделать на торте?":                    ReplyQuestion,
		"Да, можем. Какую начинку?":                          ReplyQuestion,
		"Нужна предоплата 5000 тг на Kaspi +7 701 000 00 00": ReplyPrepayment,
		"К сожалению, на 5 декабря не сможем":                ReplyDeclined,
		"👍": ReplyOther,
		"Алдын ала төлем 3000 теңге":                      ReplyPrepayment,
		"Оставьте, пожалуйста, номер телефона для связи?": ReplyQuestion,
	}
	for text, want := range cases {
		if got := Classify(text).Kind; got != want {
			t.Errorf("Classify(%q) = %s, want %s", text, got, want)
		}
	}
	if r := Classify("Подскажите ваш номер телефона"); !r.Personal {
		t.Fatal("phone question must be personal")
	}
	if a := Classify("Предоплата 5000 тг на Kaspi").Amount; a != "5 000 ₸" {
		t.Fatalf("amount = %q", a)
	}
}

func TestParseTime(t *testing.T) {
	for in, want := range map[string]string{"давайте в 18:30": "18:30", "к 17.00": "17:00", "в 18": "18:00", "ок": "", "на 5 декабря": "", "в 5 декабря": "", "в 19 часов": "19:00"} {
		if got := ParseTime(in); got != want {
			t.Errorf("ParseTime(%q) = %q, want %q", in, got, want)
		}
	}
}

func testOrder() Order {
	return Order{Chat: "wag:1@g.us", Author: "wa:+77010000001", AuthorName: "Рауан", Business: "Тәп-Тәтті",
		Item: "торт «Трилече»", Date: "2026-12-05", Time: "18:00", Fulfillment: "самовывоз",
		Branch: &Branch{Name: "Тәп-Тәтті", Address: "Сарайшык 5", Phone: "+77011112233", Hours: "10:00–21:00"}}
}

func TestStatusTextOnEveryStatus(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Almaty")
	o := testOrder()
	o.FirstSentAt, o.ZizCount = time.Date(2026, 12, 4, 16, 10, 0, 0, loc), 1
	want := map[Status]string{
		ChoosingBranch:  "с какой точки",
		NeedTime:        "другое время",
		AwaitingConfirm: "«Да»",
		Sent:            "Ждём ответа Тәп-Тәтті с 16:10, написали 1 раз",
		Silent:          "позвонить",
		Question:        "спросили: «Какую надпись?» — что ответить?",
		Prepayment:      "просят предоплату 5 000 ₸",
		Confirmed:       "✅ Тәп-Тәтті подтвердили: торт «Трилече», самовывоз 5.12 в 18:00, Сарайшык 5",
		Declined:        "отказали",
	}
	o.Question, o.Amount = "Какую надпись?", "5 000 ₸"
	for st, s := range want {
		o.Status = st
		if got := StatusText(o, loc); !strings.Contains(got, s) {
			t.Errorf("%s: %q lacks %q", st, got, s)
		}
	}
}

func TestIsStatusQuery(t *testing.T) {
	o := testOrder()
	for _, q := range []string{"Ziz, что там с тортом?", "что там с заказом", "как там Тәп-Тәтті, ответили?", "ну что, трилече подтвердили?"} {
		if !IsStatusQuery(q, o, false) {
			t.Errorf("%q must be a status query", q)
		}
	}
	for _, q := range []string{"что там с погодой", "купи хлеба", "как там Маша?"} {
		if IsStatusQuery(q, o, false) {
			t.Errorf("%q is not about the order", q)
		}
	}
	if !IsStatusQuery("что там?", o, true) {
		t.Error("an addressed short «что там?» counts")
	}
}

func TestSilenceRemindsThenEscalatesOnlyInWorkingHours(t *testing.T) {
	loc, _ := time.LoadLocation("Asia/Almaty")
	o := testOrder()
	o.Status, o.ThreadID = Sent, "b1"
	o.LastZizAt = time.Date(2026, 12, 4, 16, 10, 0, 0, loc)
	if Silence(o, o.LastZizAt.Add(29*time.Minute)) != SilenceNone || Silence(o, o.LastZizAt.Add(30*time.Minute)) != SilenceRemind {
		t.Fatal("remind at 30 min")
	}
	o.Reminded, o.LastZizAt = true, o.LastZizAt.Add(30*time.Minute)
	if Silence(o, o.LastZizAt.Add(59*time.Minute)) != SilenceNone || Silence(o, o.LastZizAt.Add(60*time.Minute)) != SilenceEscalate {
		t.Fatal("escalate after 60 more min")
	}
	night := testOrder()
	night.Status, night.ThreadID = Sent, "b2"
	night.LastZizAt = time.Date(2026, 12, 4, 21, 50, 0, 0, loc)
	if Silence(night, night.LastZizAt.Add(time.Hour)) != SilenceNone {
		t.Fatal("no reminder while the branch is closed")
	}
}

func TestStoreIsEncryptedAndFindsByThreadAndAuthor(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	o, err := s.Create(testOrder())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Update(o.ID, func(o *Order) error {
		o.ThreadID, o.Status, o.Question = "b1", Question, "Какую надпись?"
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	raw, _ := os.ReadFile(filepath.Join(dir, "orders.json"))
	if bytes.Contains(raw, []byte("Трилече")) || bytes.Contains(raw, []byte("Сарайшык")) {
		t.Fatal("orders.json is not encrypted")
	}
	again, err := Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := again.ByThread("b1"); !ok || got.ID != o.ID {
		t.Fatalf("ByThread = %+v %v", got, ok)
	}
	if _, ok := again.WaitingAuthor("wag:1@g.us", "wa:+77010000001"); !ok {
		t.Fatal("WaitingAuthor")
	}
	if _, ok := again.WaitingAuthor("wag:1@g.us", "wa:+77019999999"); ok {
		t.Fatal("another member is not the author")
	}
	if len(again.Active("wag:1@g.us")) != 1 || len(again.Active("tg:1")) != 0 {
		t.Fatal("Active by chat")
	}
}
