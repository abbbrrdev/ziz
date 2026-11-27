package task

import (
	"testing"
	"time"
)

func TestCreateAndGet(t *testing.T) {
	s, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	tk, err := s.Create("tg:1", "Найти барбера на субботу", nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if tk.ID == "" || tk.Status != StatusActive {
		t.Fatalf("%+v", tk)
	}
	got, err := s.Get(tk.ID)
	if err != nil || got.Goal != "Найти барбера на субботу" {
		t.Fatalf("got=%+v err=%v", got, err)
	}
	if _, err := s.Create("", "x", nil, time.Time{}); err == nil {
		t.Fatal("empty owner should be rejected")
	}
}

func TestListAndActive(t *testing.T) {
	s, _ := Open(t.TempDir(), testKey)
	a, _ := s.Create("tg:1", "A", nil, time.Time{})
	time.Sleep(time.Millisecond)
	b, _ := s.Create("tg:1", "B", nil, time.Time{})
	if _, err := s.Create("tg:2", "C", nil, time.Time{}); err != nil {
		t.Fatal(err)
	}

	list := s.List("tg:1")
	if len(list) != 2 || list[0].ID != b.ID || list[1].ID != a.ID {
		t.Fatalf("list should be most-recently-updated first: %+v", list)
	}

	if _, err := s.Done(a.ID, "готово"); err != nil {
		t.Fatal(err)
	}
	active := s.Active("tg:1", 5)
	if len(active) != 1 || active[0].ID != b.ID {
		t.Fatalf("done task must not be active: %+v", active)
	}
}

func TestActiveCapsAtLimit(t *testing.T) {
	s, _ := Open(t.TempDir(), testKey)
	for i := 0; i < 8; i++ {
		if _, err := s.Create("tg:1", "task", nil, time.Time{}); err != nil {
			t.Fatal(err)
		}
	}
	if got := s.Active("tg:1", 5); len(got) != 5 {
		t.Fatalf("got %d, want 5", len(got))
	}
}

func TestUpdate(t *testing.T) {
	s, _ := Open(t.TempDir(), testKey)
	tk, _ := s.Create("tg:1", "Ужин", nil, time.Time{})
	updated, err := s.Update(tk.ID, func(x *Task) {
		x.Waiting = "ответ заведения"
		x.Plan = []Step{{Text: "найти место"}, {Text: "написать"}}
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Waiting != "ответ заведения" || len(updated.Plan) != 2 {
		t.Fatalf("%+v", updated)
	}
	if _, err := s.Update("nope", func(*Task) {}); err == nil {
		t.Fatal("unknown id should error")
	}
}

func TestAddLinkAndFindByLink(t *testing.T) {
	s, _ := Open(t.TempDir(), testKey)
	tk, _ := s.Create("tg:1", "Барбер", nil, time.Time{})
	if err := s.AddLink(tk.ID, LinkOutreach, "b1a2b3"); err != nil {
		t.Fatal(err)
	}
	// idempotent: adding the same link twice shouldn't duplicate it
	if err := s.AddLink(tk.ID, LinkOutreach, "b1a2b3"); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(tk.ID)
	if err != nil || len(got.Links) != 1 {
		t.Fatalf("got=%+v err=%v", got, err)
	}

	found, ok := s.FindByLink(LinkOutreach, "b1a2b3")
	if !ok || found.ID != tk.ID {
		t.Fatalf("found=%+v ok=%v", found, ok)
	}
	if _, ok := s.FindByLink(LinkOutreach, "unknown"); ok {
		t.Fatal("unknown ref should not resolve")
	}

	if _, err := s.Cancel(tk.ID, "отменено"); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.FindByLink(LinkOutreach, "b1a2b3"); ok {
		t.Fatal("a cancelled (terminal) task should not be found by link anymore")
	}
}

func TestDue(t *testing.T) {
	s, _ := Open(t.TempDir(), testKey)
	now := time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)
	tk, _ := s.Create("tg:1", "A", nil, time.Time{})
	if due := s.Due(now); len(due) != 0 {
		t.Fatalf("no NextCheck set: %+v", due)
	}
	if _, err := s.Update(tk.ID, func(x *Task) { x.NextCheck = now.Add(-time.Minute) }); err != nil {
		t.Fatal(err)
	}
	due := s.Due(now)
	if len(due) != 1 || due[0].ID != tk.ID {
		t.Fatalf("%+v", due)
	}
	if due := s.Due(now.Add(-time.Hour)); len(due) != 0 {
		t.Fatalf("not due yet: %+v", due)
	}

	if _, err := s.Done(tk.ID, ""); err != nil {
		t.Fatal(err)
	}
	if due := s.Due(now); len(due) != 0 {
		t.Fatal("a terminal task must never be due")
	}
}

func TestOverdueFiresOnce(t *testing.T) {
	s, _ := Open(t.TempDir(), testKey)
	now := time.Date(2026, 11, 13, 12, 0, 0, 0, time.UTC)
	tk, _ := s.Create("tg:1", "A", nil, now.Add(-time.Hour))

	overdue := s.Overdue(now)
	if len(overdue) != 1 || overdue[0].ID != tk.ID {
		t.Fatalf("%+v", overdue)
	}
	if _, err := s.Update(tk.ID, func(x *Task) { x.DeadlineNotified = true }); err != nil {
		t.Fatal(err)
	}
	if overdue := s.Overdue(now); len(overdue) != 0 {
		t.Fatal("must not fire twice")
	}
}

func TestPersistsAcrossReopen(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	tk, err := s.Create("tg:1", "Барбер", []Step{{Text: "найти место"}}, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if err := s.AddLink(tk.ID, LinkOutreach, "b1a2b3"); err != nil {
		t.Fatal(err)
	}

	s2, err := Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s2.Get(tk.ID)
	if err != nil || len(got.Plan) != 1 || len(got.Links) != 1 {
		t.Fatalf("got=%+v err=%v", got, err)
	}
	if _, ok := s2.FindByLink(LinkOutreach, "b1a2b3"); !ok {
		t.Fatal("link should survive reopening data/tasks.json")
	}
}

func TestCreateFollowup(t *testing.T) {
	s, _ := Open(t.TempDir(), testKey)
	checkAt := time.Date(2026, 11, 13, 14, 0, 0, 0, time.UTC)
	f, err := s.CreateFollowup("tg:1", "напомнить про кино", "сказал в четверг, что хочет в кино на выходных", checkAt, 2)
	if err != nil {
		t.Fatal(err)
	}
	if !f.IsFollowup() || f.Status != StatusActive || f.MaxAttempts != 2 || !f.NextCheck.Equal(checkAt) {
		t.Fatalf("%+v", f)
	}
	if len(f.Notes) != 1 || f.Notes[0].Text != "сказал в четверг, что хочет в кино на выходных" {
		t.Fatalf("why should become the first note: %+v", f.Notes)
	}
	if _, err := s.CreateFollowup("", "x", "", time.Time{}, 1); err == nil {
		t.Fatal("empty owner should be rejected")
	}
}

func TestFollowupsAreInvisibleToDealQueries(t *testing.T) {
	s, _ := Open(t.TempDir(), testKey)
	deal, err := s.Create("tg:1", "Барбер", nil, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.CreateFollowup("tg:1", "кино на выходных", "", time.Now().Add(time.Hour), 2); err != nil {
		t.Fatal(err)
	}

	list := s.List("tg:1")
	if len(list) != 1 || list[0].ID != deal.ID {
		t.Fatalf("List must only return deals: %+v", list)
	}
	active := s.Active("tg:1", 5)
	if len(active) != 1 || active[0].ID != deal.ID {
		t.Fatalf("Active must only return deals: %+v", active)
	}

	followups := s.ListFollowups("tg:1")
	if len(followups) != 1 || !followups[0].IsFollowup() {
		t.Fatalf("ListFollowups must only return followups: %+v", followups)
	}
}

func TestCreateCallMe(t *testing.T) {
	s, _ := Open(t.TempDir(), testKey)
	at := time.Date(2026, 11, 13, 7, 0, 0, 0, time.UTC)
	c, err := s.CreateCallMe("tg:1", "разбудить и напомнить про рейс", at)
	if err != nil {
		t.Fatal(err)
	}
	if c.Kind != KindCallMe || c.Status != StatusActive || !c.NextCheck.Equal(at) {
		t.Fatalf("%+v", c)
	}
	if _, err := s.CreateCallMe("", "x", at); err == nil {
		t.Fatal("empty owner should be rejected")
	}

	// call_me tasks stay out of deal listings and the "active tasks" prompt
	// block, same as followups, but do show up in Due when their time comes.
	if list := s.List("tg:1"); len(list) != 0 {
		t.Fatalf("List must not return call_me tasks: %+v", list)
	}
	if active := s.Active("tg:1", 5); len(active) != 0 {
		t.Fatalf("Active must not return call_me tasks: %+v", active)
	}
	due := s.Due(at.Add(time.Minute))
	if len(due) != 1 || due[0].ID != c.ID {
		t.Fatalf("Due must return the call_me task once its time comes: %+v", due)
	}
}

func TestLockerSerializesPerID(t *testing.T) {
	l := NewLocker()
	unlockA := l.Lock("a")
	done := make(chan struct{})
	go func() {
		unlockB := l.Lock("b") // a different id must not block
		unlockB()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("locking a different id should not block")
	}

	locked := make(chan struct{})
	go func() {
		unlock := l.Lock("a")
		close(locked)
		unlock()
	}()
	select {
	case <-locked:
		t.Fatal("same id should block until unlocked")
	case <-time.After(50 * time.Millisecond):
	}
	unlockA()
	select {
	case <-locked:
	case <-time.After(time.Second):
		t.Fatal("should unblock after unlockA")
	}
}
