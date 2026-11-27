package communities

import (
	"testing"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir(), testKey, []string{"футбол", "бег"}, 3)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestCreateValidatesTopicCityTitle(t *testing.T) {
	s := newTestStore(t)
	if _, err := s.Create("tg:1", "tgg:1", "шахматы", "Астана", "Шахклуб", "", "", true); err != ErrUnknownTopic {
		t.Fatalf("want ErrUnknownTopic, got %v", err)
	}
	if _, err := s.Create("tg:1", "tgg:1", "футбол", "", "Футбол Астана", "", "", true); err == nil {
		t.Fatal("want error on empty city")
	}
	if _, err := s.Create("tg:1", "tgg:1", "футбол", "Астана", "", "", "", true); err == nil {
		t.Fatal("want error on empty title")
	}
	if _, err := s.Create("tg:1", "", "футбол", "Астана", "Футбол Астана", "", "", true); err == nil {
		t.Fatal("want error on empty group")
	}
	c, err := s.Create("tg:1", "tgg:1", "Футбол", "Астана", "Футбол Астана", "по пятницам", "18+, уважайте друг друга", true)
	if err != nil {
		t.Fatal(err)
	}
	if c.Topic != "футбол" || c.ID == "" || c.CreatedAt.IsZero() {
		t.Fatalf("unexpected community: %+v", c)
	}
}

func TestCreateUpsertsByGroupAndChecksOwner(t *testing.T) {
	s := newTestStore(t)
	first, err := s.Create("tg:1", "tgg:1", "футбол", "Астана", "Футбол Астана", "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	second, err := s.Create("tg:1", "tgg:1", "футбол", "Астана", "Футбол Астана, новое описание", "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	if second.ID != first.ID {
		t.Fatalf("re-registering the same group must update in place, not create a new id: %s vs %s", first.ID, second.ID)
	}
	if !second.Public {
		t.Fatal("update must apply the new Public value")
	}
	if _, err := s.Create("tg:2", "tgg:1", "футбол", "Астана", "Угон", "", "", true); err != ErrOwner {
		t.Fatalf("want ErrOwner when a different handle re-registers the same group, got %v", err)
	}
}

func TestAttachInviteLink(t *testing.T) {
	s := newTestStore(t)
	if _, err := s.Create("tg:1", "tgg:1", "футбол", "Астана", "Футбол Астана", "", "", true); err != nil {
		t.Fatal(err)
	}
	c, err := s.AttachInviteLink("tgg:1", "https://t.me/+abc123")
	if err != nil {
		t.Fatal(err)
	}
	if c.InviteLink != "https://t.me/+abc123" {
		t.Fatalf("invite link not stored: %+v", c)
	}
	if _, err := s.AttachInviteLink("tgg:unknown", "https://t.me/+zzz"); err != ErrNotFound {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestFindOnlyReturnsPublicNonHiddenMatchingTopicAndCity(t *testing.T) {
	s := newTestStore(t)
	mustCreate := func(owner, group, topic, city, title string, public bool) {
		t.Helper()
		if _, err := s.Create(owner, group, topic, city, title, "", "", public); err != nil {
			t.Fatal(err)
		}
	}
	mustCreate("tg:1", "tgg:1", "футбол", "Астана", "Футбол Астана", true)
	mustCreate("tg:2", "tgg:2", "футбол", "Алматы", "Футбол Алматы", true)
	mustCreate("tg:3", "tgg:3", "бег", "Астана", "Бег Астана", true)
	mustCreate("tg:4", "tgg:4", "футбол", "Астана", "Приватный футбол", false) // not public

	got := s.Find("футбол", "Астана")
	if len(got) != 1 || got[0].Title != "Футбол Астана" {
		t.Fatalf("unexpected Find result: %+v", got)
	}
	if got := s.Find("футбол", ""); len(got) != 2 {
		t.Fatalf("empty city should match any city, got %d", len(got))
	}
	if got := s.Find("", ""); len(got) != 3 {
		t.Fatalf("empty topic+city should return every public entry, got %d", len(got))
	}
}

func TestReportDedupsAndHidesAtThreshold(t *testing.T) {
	s := newTestStore(t)
	c, err := s.Create("tg:1", "tgg:1", "футбол", "Астана", "Футбол Астана", "", "", true)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := s.Report(c.ID, "tg:complainer-a"); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Report(c.ID, "tg:complainer-a")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.ReportedBy) != 1 || got.Hidden {
		t.Fatalf("repeating the same complainant must not grow the count or hide early: %+v", got)
	}
	if _, err := s.Report(c.ID, "tg:complainer-b"); err != nil {
		t.Fatal(err)
	}
	got, err = s.Report(c.ID, "tg:complainer-c")
	if err != nil {
		t.Fatal(err)
	}
	if len(got.ReportedBy) != 3 || !got.Hidden {
		t.Fatalf("third distinct complainant must hide the community: %+v", got)
	}
	if found := s.Find("футбол", "Астана"); len(found) != 0 {
		t.Fatalf("hidden community must not appear in Find: %+v", found)
	}
	if _, err := s.Report("unknown-id", "tg:x"); err != ErrNotFound {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestByGroup(t *testing.T) {
	s := newTestStore(t)
	if _, ok := s.ByGroup("tgg:missing"); ok {
		t.Fatal("want not found")
	}
	if _, err := s.Create("tg:1", "tgg:1", "футбол", "Астана", "Футбол Астана", "", "", true); err != nil {
		t.Fatal(err)
	}
	c, ok := s.ByGroup("tgg:1")
	if !ok || c.GroupID != "tgg:1" {
		t.Fatalf("unexpected ByGroup result: %+v, %v", c, ok)
	}
}

func TestPersistsAcrossReopen(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, testKey, []string{"футбол"}, 3)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create("tg:1", "tgg:1", "футбол", "Астана", "Футбол Астана", "", "", true); err != nil {
		t.Fatal(err)
	}
	reopened, err := Open(dir, testKey, []string{"футбол"}, 3)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.Find("футбол", "Астана"); len(got) != 1 {
		t.Fatalf("data did not survive reopen: %+v", got)
	}
}
