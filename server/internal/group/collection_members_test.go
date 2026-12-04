package group

import (
	"bytes"
	"errors"
	"testing"
	"time"
)

func TestCollectionMembershipAndRecipientBinding(t *testing.T) {
	s, err := Open(t.TempDir(), bytes.Repeat([]byte{8}, 32))
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.CreateCollection("g", "creator", "", "Аня", "Подарок", 1000, nil, false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	c, err = s.SetCollectionMembers("g", c.ID, "creator", []Author{{ID: "tg:1", Name: "Аня"}, {ID: "tg:2", Name: "Бек"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Participants) != 2 || c.Participants[0].Paid || c.Participants[1].Paid {
		t.Fatalf("roster: %+v", c.Participants)
	}
	if _, err = s.BindCollectionRecipient("g", c.ID, "intruder", Author{ID: "tg:1", Name: "Аня"}); err == nil {
		t.Fatal("unauthorized binding")
	}
	if _, err = s.BindCollectionRecipient("g", c.ID, "creator", Author{ID: "tg:1", Name: "Аня"}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.MarkCollection("g", c.ID, Author{ID: "intruder", Name: "Аня"}, "Бек"); err == nil {
		t.Fatal("forged recipient")
	}
	c, err = s.MarkCollectionMember("g", c.ID, "tg:1", Author{ID: "tg:2", Name: "Бек"})
	if err != nil {
		t.Fatal(err)
	}
	// The recipient (Аня) is not a payer: dropped from the roster on binding.
	if len(c.Participants) != 1 || c.Participants[0].AuthorID != "tg:2" || !c.Participants[0].Paid {
		t.Fatalf("recipient did not mark participant / recipient still listed: %+v", c.Participants)
	}
	if _, err = s.MarkCollection("g", c.ID, Author{ID: "tg:1", Name: "Аня"}, ""); !errors.Is(err, ErrCollectionRecipient) {
		t.Fatalf("recipient self-mark err = %v, want ErrCollectionRecipient", err)
	}
	c, err = s.MarkCollection("g", c.ID, Author{ID: "tg:2", Name: "Другое имя"}, "")
	if !errors.Is(err, ErrAlreadyMarked) {
		t.Fatalf("repeat mark err = %v, want ErrAlreadyMarked", err)
	}
	if len(c.Participants) != 1 || c.Participants[0].Name != "Бек" {
		t.Fatalf("changed name duplicated: %+v", c.Participants)
	}
}

// Repeat «скинул» from Ben must not mark him twice.
func TestCollectionRepeatMarkReportsAlreadyMarked(t *testing.T) {
	s, err := Open(t.TempDir(), bytes.Repeat([]byte{8}, 32))
	if err != nil {
		t.Fatal(err)
	}
	c, _ := s.CreateCollection("g", "creator", "creator", "Орг", "Торт", 6000, []string{"Ben"}, false, time.Now())
	ben := Author{ID: "wa:77011237356@s.whatsapp.net", Name: "Ben"}
	if _, err := s.MarkCollection("g", c.ID, ben, ""); err != nil {
		t.Fatal(err)
	}
	got, err := s.MarkCollection("g", c.ID, ben, "")
	if !errors.Is(err, ErrAlreadyMarked) || len(got.Participants) != 1 || got.Participants[0].DisplayName() != "Ben" {
		t.Fatalf("err=%v participants=%+v", err, got.Participants)
	}
}

// The recipient is not counted among payers, even if the creator listed
// them by name or the channel roster includes them.
func TestCollectionRecipientExcludedFromPayers(t *testing.T) {
	s, err := Open(t.TempDir(), bytes.Repeat([]byte{8}, 32))
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.CreateCollection("g", "wa:1111", "wa:1111", "Рауан", "Торт", 6000, []string{"Рауан", "Ben"}, false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Participants) != 1 || c.Participants[0].Name != "Ben" {
		t.Fatalf("recipient listed by name: %+v", c.Participants)
	}
	c, err = s.SetCollectionMembers("g", c.ID, "wa:1111", []Author{{ID: "wa:1111", Name: "Рауан"}, {ID: "wa:2222", Name: "Ben"}}, true)
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range c.Participants {
		if p.AuthorID == "wa:1111" {
			t.Fatalf("recipient in roster: %+v", c.Participants)
		}
	}
	if _, err := s.MarkCollectionMember("g", c.ID, "wa:1111", Author{ID: "wa:1111"}); !errors.Is(err, ErrCollectionRecipient) {
		t.Fatalf("recipient marked as payer: %v", err)
	}
}

func TestDisplayNameFallsBackToLastDigits(t *testing.T) {
	cases := map[Author]string{
		{ID: "wa:77011237356@s.whatsapp.net", Name: ""}:         "…7356",
		{ID: "wa:77011237356@s.whatsapp.net", Name: "участник"}: "…7356",
		{ID: "wa:77011237356@s.whatsapp.net", Name: "Ben"}:      "Ben",
		{ID: "tg:123456789"}: "…6789",
		{ID: "x"}:            "участник",
	}
	for a, want := range cases {
		if got := DisplayName(a); got != want {
			t.Errorf("DisplayName(%+v) = %q, want %q", a, got, want)
		}
	}
}

// A nameless WhatsApp member is stored under the digits fallback and later
// upgraded to the real name once the channel knows it.
func TestCollectionNamelessMemberGetsDigitsThenName(t *testing.T) {
	s, err := Open(t.TempDir(), bytes.Repeat([]byte{8}, 32))
	if err != nil {
		t.Fatal(err)
	}
	c, _ := s.CreateCollection("g", "creator", "creator", "Орг", "Торт", 6000, nil, false, time.Now())
	id := "wa:77011237356@s.whatsapp.net"
	c, err = s.MarkCollection("g", c.ID, Author{ID: id}, "")
	if err != nil || len(c.Participants) != 1 || c.Participants[0].Name != "…7356" {
		t.Fatalf("err=%v participants=%+v", err, c.Participants)
	}
	c, _ = s.SetCollectionMembers("g", c.ID, "creator", []Author{{ID: id, Name: "Ben"}}, false)
	if c.Participants[0].Name != "Ben" {
		t.Fatalf("name not upgraded: %+v", c.Participants)
	}
}

func TestCollectionSelfReportPhrases(t *testing.T) {
	for _, s := range []string{"скинул", "Я перевел!", "аудардым", "Мен жібердім", "I paid", "transferred"} {
		if !IsCollectionSelfReport(s) {
			t.Errorf("not recognized %q", s)
		}
	}
	for _, s := range []string{"не скинул", "кто скинул?", "я не оплатил", "когда аудардым?", "not paid", "I sent the photo", ""} {
		if IsCollectionSelfReport(s) {
			t.Errorf("false claim %q", s)
		}
	}
}

func TestCollectionAnonymousRosterIDs(t *testing.T) {
	s, err := Open(t.TempDir(), bytes.Repeat([]byte{7}, 32))
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.CreateCollection("g", "owner", "owner", "", "Сбор", 100, nil, false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	c, err = s.SetCollectionMembers("g", c.ID, "owner", []Author{{ID: "wa:one"}, {ID: "wa:two"}}, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Participants) != 2 || c.Participants[0].Name != "участник" || !c.MembersComplete {
		t.Fatalf("roster: %+v", c)
	}
	c, err = s.MarkCollection("g", c.ID, Author{ID: "wa:two"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if c.Participants[0].Paid || !c.Participants[1].Paid {
		t.Fatalf("wrong participant: %+v", c.Participants)
	}
}

func TestCollectionRequestedPhrases(t *testing.T) {
	for _, phrase := range []string{"отправил 5к", "готово, скинул", "перевёл", "жібердім", "sent"} {
		if !IsCollectionSelfReport(phrase) {
			t.Errorf("not recognized: %s", phrase)
		}
	}
	for _, phrase := range []string{"скинул фото", "завтра отправил 5к", "готово, скинул файл"} {
		if IsCollectionSelfReport(phrase) {
			t.Errorf("false positive: %s", phrase)
		}
	}
}
