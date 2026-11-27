package outreach

import (
	"context"
	"strconv"
	"strings"
	"testing"
	"time"
)

type sent struct{ to, text string }

type fakeSender struct{ out []sent }

func (f *fakeSender) Send(_ context.Context, to, text string) error {
	f.out = append(f.out, sent{to, text})
	return nil
}

func open(t *testing.T, mode string) (*Service, *fakeSender, *time.Time) {
	t.Helper()
	f := &fakeSender{}
	s, err := Open(t.TempDir(), f, mode, "+77713061616", 15*time.Minute, []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 6, 14, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	return s, f, &now
}

func TestTestModeRedirectsAndRoutesReplies(t *testing.T) {
	s, f, now := open(t, ModeTest)
	ctx := context.Background()

	th, err := s.Start(ctx, "tg:1", "Хинкальная", "8 701 111 22 33", "столик на 4, сегодня 19:00", "Здравствуйте! Можно столик на 4 на 19:00?")
	if err != nil {
		t.Fatal(err)
	}
	if f.out[0].to != "wa:+77713061616" || !strings.Contains(f.out[0].text, "Хинкальная") || !strings.Contains(f.out[0].text, "+77011112233") {
		t.Fatalf("first message = %+v", f.out[0])
	}
	if th.Phone != "+77011112233" || th.Target != "+77713061616" || !th.Waiting() {
		t.Fatalf("thread = %+v", th)
	}

	// the "administrator" (the test number) answers from its WhatsApp chat
	got, ok := s.Incoming("wa:77713061616@s.whatsapp.net", []string{"+77713061616"}, "Есть только на 19:30")
	if !ok || got.ID != th.ID || got.Waiting() {
		t.Fatalf("incoming = %+v ok=%v", got, ok)
	}
	// unrelated contacts are not business replies
	if _, ok := s.Incoming("wa:77000000000@s.whatsapp.net", []string{"+77000000000"}, "привет"); ok {
		t.Fatal("stranger matched a thread")
	}

	// the reply goes back to the chat the answer came from; no test header any more
	if _, err := s.Reply(ctx, "tg:1", th.ID, "Давайте 19:30, на имя Рауан"); err != nil {
		t.Fatal(err)
	}
	if last := f.out[len(f.out)-1]; last.to != "wa:+77713061616" || strings.Contains(last.text, "ТЕСТ") {
		t.Fatalf("reply = %+v", last)
	}
	if _, err := s.Reply(ctx, "tg:2", th.ID, "чужой"); err == nil {
		t.Fatal("another person must not use the thread")
	}

	// silence for 15 minutes → reported once
	*now = now.Add(16 * time.Minute)
	if st := s.Stale(); len(st) != 1 || st[0].ID != th.ID {
		t.Fatalf("stale = %+v", st)
	}
	if st := s.Stale(); len(st) != 0 {
		t.Fatal("stale must be reported once")
	}

	if _, err := s.Close("tg:1", th.ID, "confirmed", "19:30 на 4"); err != nil {
		t.Fatal(err)
	}
	if len(s.Active("tg:1")) != 0 {
		t.Fatal("closed thread still active")
	}
	if _, ok := s.Incoming("wa:77713061616@s.whatsapp.net", nil, "ещё что-то"); ok {
		t.Fatal("closed thread must not catch messages")
	}
}

func TestTestModeRoutesNumberedRFQReplies(t *testing.T) {
	s, _, _ := open(t, ModeTest)
	ctx := context.Background()
	first, err := s.StartRFQ(ctx, "tg:1", "Первое место", "+77011112233", "банкет", "Здравствуйте", 1)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.StartRFQ(ctx, "tg:1", "Второе место", "+77022223344", "банкет", "Здравствуйте", 2)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := s.Incoming("wa:77713061616@s.whatsapp.net", []string{"+77713061616"}, "1: Есть, депозит 50 тыс")
	if !ok || got.ID != first.ID || got.ID == second.ID {
		t.Fatalf("numbered reply routed to %+v, want %s", got, first.ID)
	}
	last := got.Messages[len(got.Messages)-1]
	if last.Text != "Есть, депозит 50 тыс" {
		t.Fatalf("prefix was not removed: %+v", last)
	}
}

func TestTestModeKeepsRFQLabelsUniqueAcrossRequests(t *testing.T) {
	s, _, _ := open(t, ModeTest)
	ctx := context.Background()
	first, err := s.StartRFQ(ctx, "tg:1", "Первый RFQ", "+77011112233", "банкет", "Здравствуйте", 1)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.StartRFQ(ctx, "tg:1", "Второй RFQ", "+77011112233", "другой банкет", "Здравствуйте", 1)
	if err != nil {
		t.Fatal(err)
	}
	if first.TestLabel == second.TestLabel || first.ID == second.ID {
		t.Fatalf("parallel RFQ threads collided: first=%+v second=%+v", first, second)
	}
	got, ok := s.Incoming("wa:77713061616@s.whatsapp.net", []string{"+77713061616"}, strconv.Itoa(second.TestLabel)+": есть")
	if !ok || got.ID != second.ID {
		t.Fatalf("unique label did not route second RFQ: %+v", got)
	}
}

func TestPersistence(t *testing.T) {
	dir := t.TempDir()
	f := &fakeSender{}
	s, _ := Open(dir, f, ModeLive, "", time.Minute, []byte("01234567890123456789012345678901"))
	th, err := s.Start(context.Background(), "tg:1", "Барбер", "+77011112233", "стрижка", "Здравствуйте!")
	if err != nil || f.out[0].to != "wa:+77011112233" || strings.Contains(f.out[0].text, "ТЕСТ") {
		t.Fatalf("live start: %v %+v", err, f.out)
	}
	s2, err := Open(dir, f, ModeLive, "", time.Minute, []byte("01234567890123456789012345678901"))
	if err != nil || len(s2.Active("tg:1")) != 1 || s2.Active("tg:1")[0].ID != th.ID {
		t.Fatalf("reopen: %v %+v", err, s2.Active("tg:1"))
	}
}

func TestDisabled(t *testing.T) {
	for _, mode := range []string{ModeOff, ""} {
		s, _, _ := open(t, mode)
		if _, err := s.Start(context.Background(), "tg:1", "x", "+77011112233", "", "hi"); err == nil {
			t.Fatalf("mode %q must refuse", mode)
		}
	}
	s, _ := Open(t.TempDir(), &fakeSender{}, ModeTest, "", time.Minute, []byte("01234567890123456789012345678901"))
	if _, err := s.Start(context.Background(), "tg:1", "x", "+77011112233", "", "hi"); err == nil {
		t.Fatal("test mode without a test number must refuse")
	}
}

func TestNormalizePhone(t *testing.T) {
	for in, want := range map[string]string{
		"+7 701 123-45-67":              "+77011234567",
		"87011234567":                   "+77011234567",
		"77011234567@s.whatsapp.net":    "+77011234567",
		"77011234567:12@s.whatsapp.net": "+77011234567",
		"https://wa.me/77011234567":     "+77011234567",
		"123456789012345@lid":           "",
		"12":                            "",
	} {
		if got := NormalizePhone(in); got != want {
			t.Errorf("NormalizePhone(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestResolveForgivesBadIDs(t *testing.T) {
	s, f, _ := open(t, ModeTest)
	ctx := context.Background()
	th, _ := s.Start(ctx, "tg:1", "Nana Restaurant", "+77765998855", "столик", "Здравствуйте!")
	for _, ref := range []string{th.ID, "#" + strings.ToUpper(th.ID), "«" + th.ID + "»", "+7 776 599 88 55", "nana", "переписка " + th.ID, "что-то не то"} {
		if _, err := s.Reply(ctx, "tg:1", ref, "ок"); err != nil {
			t.Errorf("ref %q: %v", ref, err)
		}
	}
	// two open threads: a wrong id is an error that lists them
	s.Start(ctx, "tg:1", "Дереджани", "+77172282900", "столик", "Здравствуйте!")
	if _, err := s.Reply(ctx, "tg:1", "zzz", "ок"); err == nil || !strings.Contains(err.Error(), "Дереджани") {
		t.Fatalf("err = %v", err)
	}
	if _, err := s.Reply(ctx, "tg:1", "дереджани", "ок"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Reply(ctx, "tg:2", th.ID, "чужой"); err == nil {
		t.Fatal("another person's thread must not resolve")
	}
	_ = f
}
