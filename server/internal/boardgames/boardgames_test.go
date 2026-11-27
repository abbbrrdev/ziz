package boardgames

import (
	"testing"
	"time"
)

var almaty = func() *time.Location {
	loc, err := time.LoadLocation("Asia/Almaty")
	if err != nil {
		return time.UTC
	}
	return loc
}()

func openTest(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestCreateValidatesOptionsAndComputesExpiry(t *testing.T) {
	s := openTest(t)
	now := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	m, err := s.Create("tg:1", "без алкоголя", []Option{
		{Label: "Пятница", DateISO: "2026-11-27", Time: "19:00"},
		{Label: "Субсота", DateISO: "2026-11-28"},
	}, almaty, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(m.Options) != 2 || m.Options[0].ID == "" || m.Options[0].ID == m.Options[1].ID {
		t.Fatalf("options must get distinct ids: %#v", m.Options)
	}
	// Latest option is 2026-11-28; expiry = end of that day + 24h.
	wantNotBefore := time.Date(2026, 11, 29, 0, 0, 0, 0, almaty)
	if m.ExpiresAt.Before(wantNotBefore) {
		t.Fatalf("expiry %v is before the last option's day + 24h (%v)", m.ExpiresAt, wantNotBefore)
	}
}

func TestCreateRejectsBadInput(t *testing.T) {
	s := openTest(t)
	now := time.Now()
	cases := []struct {
		name    string
		owner   string
		options []Option
	}{
		{"no owner", "", []Option{{Label: "Пятница", DateISO: "2026-11-27"}}},
		{"no options", "tg:1", nil},
		{"too many options", "tg:1", make([]Option, 9)},
		{"empty label", "tg:1", []Option{{Label: "", DateISO: "2026-11-27"}}},
		{"bad date", "tg:1", []Option{{Label: "Пятница", DateISO: "27 ноября"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			for i := range c.options {
				if c.options[i].Label == "" && c.options[i].DateISO == "" {
					c.options[i] = Option{Label: "x", DateISO: "2026-11-27"}
				}
			}
			if _, err := s.Create(c.owner, "", c.options, almaty, now); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestChooseRejectsUnknownOptionAndWrongOwner(t *testing.T) {
	s := openTest(t)
	m, err := s.Create("tg:1", "", []Option{{Label: "Пятница", DateISO: "2026-11-27"}}, almaty, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Choose("tg:1", m.ID, "does-not-exist"); err == nil {
		t.Fatal("expected an error for an unknown option id")
	}
	if _, err := s.Choose("tg:2", m.ID, m.Options[0].ID); err != ErrOwner {
		t.Fatalf("err = %v, want ErrOwner", err)
	}
	chosen, err := s.Choose("tg:1", m.ID, m.Options[0].ID)
	if err != nil {
		t.Fatal(err)
	}
	if !chosen.Closed || chosen.ChosenID != m.Options[0].ID {
		t.Fatalf("choose did not stick: %#v", chosen)
	}
	o, ok := chosen.Chosen()
	if !ok || o.ID != m.Options[0].ID {
		t.Fatalf("Chosen() = %#v, %v", o, ok)
	}
}

func TestActiveForOwnerSkipsClosedAndOthersMeetups(t *testing.T) {
	s := openTest(t)
	closed, err := s.Create("tg:1", "", []Option{{Label: "A", DateISO: "2026-11-27"}}, almaty, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Choose("tg:1", closed.ID, closed.Options[0].ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create("tg:2", "", []Option{{Label: "B", DateISO: "2026-11-27"}}, almaty, time.Now()); err != nil {
		t.Fatal(err)
	}
	active, err := s.Create("tg:1", "", []Option{{Label: "C", DateISO: "2026-11-27"}}, almaty, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	got, ok := s.ActiveForOwner("tg:1")
	if !ok || got.ID != active.ID {
		t.Fatalf("ActiveForOwner = %#v, %v, want %s", got, ok, active.ID)
	}
}

func TestAttachPollAndSiteThenDeleteAll(t *testing.T) {
	s := openTest(t)
	m, err := s.Create("tg:1", "", []Option{{Label: "A", DateISO: "2026-11-27"}}, almaty, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AttachPoll("tg:1", m.ID, "tgg:1", "poll-1"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.AttachSite("tg:1", m.ID, "slug-1"); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get("tg:1", m.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got.PollID != "poll-1" || got.GroupID != "tgg:1" || got.SiteSlug != "slug-1" {
		t.Fatalf("attach did not stick: %#v", got)
	}
	if _, err := s.Get("tg:2", m.ID); err != ErrOwner {
		t.Fatalf("err = %v, want ErrOwner", err)
	}
	if _, err := s.Create("tg:2", "", []Option{{Label: "B", DateISO: "2026-11-27"}}, almaty, time.Now()); err != nil {
		t.Fatal(err)
	}
	n, err := s.DeleteAll("tg:1")
	if err != nil || n != 1 {
		t.Fatalf("DeleteAll = %d, %v, want 1, nil", n, err)
	}
	if _, err := s.Get("tg:1", m.ID); err != ErrNotFound {
		t.Fatalf("meetup survived DeleteAll: err=%v", err)
	}
	if _, ok := s.ActiveForOwner("tg:2"); !ok {
		t.Fatal("DeleteAll must not touch another owner's meetup")
	}
}
