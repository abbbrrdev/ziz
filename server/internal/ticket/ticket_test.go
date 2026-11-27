package ticket

import (
	"testing"
	"time"
)

func TestLifecycle(t *testing.T) {
	s, e := Open(t.TempDir(), make([]byte, 32))
	if e != nil {
		t.Fatal(e)
	}
	r, e := s.Create(Ticket{Owner: "tg:1", Summary: "банкет", Context: "не ответили"})
	if e != nil || r.Status != StatusNew {
		t.Fatalf("%+v %v", r, e)
	}
	r, e = s.Take(r.ID, "tg:2")
	if e != nil || r.Status != StatusTaken {
		t.Fatalf("%+v %v", r, e)
	}
	r, e = s.AddMessage(r.ID, Message{From: "tg:2", Text: "Уточняю"})
	if e != nil || len(r.Messages) != 1 {
		t.Fatal(e, r)
	}
	r, e = s.Close(r.ID, StatusDone, "готово")
	if e != nil || !Terminal(r.Status) {
		t.Fatal(e, r)
	}
	if _, e = s.Rate("tg:1", r.ID, 5); e != nil {
		t.Fatal(e)
	}
}
func TestReminderOnlyOnce(t *testing.T) {
	s, _ := Open(t.TempDir(), make([]byte, 32))
	r, _ := s.Create(Ticket{Owner: "u", Summary: "x"})
	if got := s.UnclaimedBefore(time.Now()); len(got) != 1 || got[0].ID != r.ID {
		t.Fatal(got)
	}
	if got := s.UnclaimedBefore(time.Now()); len(got) != 0 {
		t.Fatal(got)
	}
}
