package group

import (
	"bytes"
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
	if !c.Participants[1].Paid {
		t.Fatal("recipient did not mark participant")
	}
	c, err = s.MarkCollection("g", c.ID, Author{ID: "tg:1", Name: "Другое имя"}, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Participants) != 2 || !c.Participants[0].Paid {
		t.Fatalf("changed name duplicated: %+v", c.Participants)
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
