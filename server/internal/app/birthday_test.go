package app

import (
	"context"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/people"
)

func setBirthdayPeople(t *testing.T, a *app, owner, name, birthday string) *people.Store {
	t.Helper()
	p, err := people.Open(t.TempDir(), []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Upsert(people.Person{Owner: owner, Name: name, Birthday: birthday, Likes: []string{"пионы"}, Source: "chat"}); err != nil {
		t.Fatal(err)
	}
	a.people = p
	a.agent.SetPeople(p)
	return p
}

func TestTickBirthdaysSendsSevenAndOneDayOnce(t *testing.T) {
	llm := &taskScriptedLLM{chatReply: "Идея 1, идея 2, идея 3"}
	a, _, _, d, sender := newTaskTestApp(t, llm)
	now := time.Date(2026, 11, 12, 12, 0, 0, 0, a.cfg.Location)
	a.clock = func() time.Time { return now }
	p := setBirthdayPeople(t, a, "tg:1", "Дана", "11-19")
	if _, err := p.Upsert(people.Person{Owner: "tg:2", Name: "Аян", Birthday: "11-13", Source: "chat"}); err != nil {
		t.Fatal(err)
	}

	a.tickBirthdays(context.Background(), d)
	got := waitForSent(t, sender, 2)
	if got[0] != "tg:1|Идея 1, идея 2, идея 3" || got[1] != "tg:2|Идея 1, идея 2, идея 3" {
		t.Fatalf("sent = %v", got)
	}
	a.tickBirthdays(context.Background(), d)
	time.Sleep(100 * time.Millisecond)
	if got := sender.snapshot(); len(got) != 2 {
		t.Fatalf("birthday reminders repeated: %v", got)
	}
}

func TestTickBirthdaysRespectsQuietHours(t *testing.T) {
	llm := &taskScriptedLLM{chatReply: "не должен быть отправлен"}
	a, _, _, d, sender := newTaskTestApp(t, llm)
	now := time.Date(2026, 11, 12, 23, 0, 0, 0, a.cfg.Location)
	a.clock = func() time.Time { return now }
	p := setBirthdayPeople(t, a, "tg:1", "Дана", "11-19")

	a.tickBirthdays(context.Background(), d)
	time.Sleep(100 * time.Millisecond)
	if got := sender.snapshot(); len(got) != 0 {
		t.Fatalf("quiet-hours birthday reminder sent: %v", got)
	}
	if due := p.Due(now.Add(10 * time.Hour)); len(due) != 1 || due[0].Days != 6 {
		t.Fatalf("quiet-hours reminder should remain due in the morning: %+v", due)
	}
}
