package people

import (
	"testing"
	"time"
)

func TestUpsertMergesWithoutDuplicate(t *testing.T) {
	s, err := Open(t.TempDir(), []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Upsert(Person{Owner: "tg:1", Name: "Дана", Birthday: "03-14", Likes: []string{"пионы"}, Source: "chat"}); err != nil {
		t.Fatal(err)
	}
	p, err := s.Upsert(Person{Owner: "tg:1", Name: "дана", Likes: []string{"кофе", "пионы"}, Notes: "любит фильтр", Source: "chat"})
	if err != nil {
		t.Fatal(err)
	}
	if p.Birthday != "03-14" || len(p.Likes) != 2 || p.Notes != "любит фильтр" {
		t.Fatalf("person = %+v", p)
	}
	if got := s.List("tg:1"); len(got) != 1 {
		t.Fatalf("people = %+v", got)
	}
}

func TestGoogleImportDoesNotReplaceManuallySavedBirthday(t *testing.T) {
	s, err := Open(t.TempDir(), []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Upsert(Person{Owner: "tg:1", Name: "Дана", Birthday: "03-14", Source: "chat"}); err != nil {
		t.Fatal(err)
	}
	p, err := s.Upsert(Person{Owner: "tg:1", Name: "Дана", Birthday: "03-15", Source: "google"})
	if err != nil {
		t.Fatal(err)
	}
	if p.Birthday != "03-14" || p.Source != "chat" {
		t.Fatalf("Google import overwrote manual memory: %+v", p)
	}
}

func TestDueSevenAndOneDayAndNoRepeat(t *testing.T) {
	s, err := Open(t.TempDir(), []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Upsert(Person{Owner: "tg:1", Name: "Дана", Birthday: "03-14", Source: "chat"}); err != nil {
		t.Fatal(err)
	}
	loc := time.UTC
	seven := time.Date(2026, 3, 7, 12, 0, 0, 0, loc)
	due := s.Due(seven)
	if len(due) != 1 || due[0].Days != 7 {
		t.Fatalf("seven-day due = %+v", due)
	}
	if err := s.MarkReminded("tg:1", "Дана", 7, due[0].BirthdayYear); err != nil {
		t.Fatal(err)
	}
	if got := s.Due(seven); len(got) != 0 {
		t.Fatalf("seven-day reminder repeated: %+v", got)
	}
	one := time.Date(2026, 3, 13, 12, 0, 0, 0, loc)
	due = s.Due(one)
	if len(due) != 1 || due[0].Days != 1 {
		t.Fatalf("one-day due = %+v", due)
	}
}

func TestNextBirthdayLeapDay(t *testing.T) {
	got, ok := NextBirthday("02-29", time.Date(2027, 1, 1, 9, 0, 0, 0, time.UTC))
	if !ok || got.Format(time.DateOnly) != "2027-02-28" {
		t.Fatalf("next birthday = %v, %v", got, ok)
	}
}
