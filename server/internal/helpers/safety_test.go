package helpers

import (
	"strings"
	"testing"
)

func TestConcernSignalRealPhrasings(t *testing.T) {
	cases := []string{
		"я сутки не ела, не хочу есть вообще",
		"ничего не ем второй день подряд",
		"вызвала рвоту после того как переела",
		"ненавижу своё тело, не заслуживаю еды",
		"я жирная корова, не имею права есть",
		"аштықпын, тамақ ішуге хақым жоқ",
		"өз денемді жек көремін",
	}
	for _, text := range cases {
		if !ConcernSignal(text) {
			t.Errorf("ConcernSignal(%q) = false, want true", text)
		}
	}
}

func TestConcernSignalCaseInsensitive(t *testing.T) {
	if !ConcernSignal("Я СУТКИ НЕ ЕЛА") {
		t.Fatal("expected a case-insensitive match")
	}
}

func TestConcernSignalBenignTextDoesNotTrigger(t *testing.T) {
	benign := []string{
		"съел борщ и котлету, было вкусно",
		"сегодня не было времени нормально поесть, перехватил бутерброд",
		"пропустил зал сегодня, устал",
		"не ем мясо, я вегетарианец",
		"хочу похудеть к лету на 3 кг",
	}
	for _, text := range benign {
		if ConcernSignal(text) {
			t.Errorf("ConcernSignal(%q) = true, want false", text)
		}
	}
}

func TestSupportReplyNeverMentionsNumbers(t *testing.T) {
	for _, lang := range []string{"ru", "kk", "en"} {
		reply := SupportReply(lang)
		if reply == "" {
			t.Fatalf("empty reply for %s", lang)
		}
		for _, d := range "0123456789" {
			if strings.ContainsRune(reply, d) {
				t.Fatalf("support reply for %s must never contain digits: %q", lang, reply)
			}
		}
	}
}
