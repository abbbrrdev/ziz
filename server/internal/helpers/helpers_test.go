package helpers

import (
	"testing"
	"time"
)

func testHelper(owner string, kind Kind) Helper {
	return Helper{Owner: owner, Kind: kind, Name: "Трекер питания", Icon: "🍽️", Goal: "есть осознанно",
		Instructions: "пришли фото тарелки", CheckinTimes: []string{"19:00"}}
}

func TestCreateAssignsIDAndSlug(t *testing.T) {
	s := &Store{path: t.TempDir() + "/helpers.json", key: []byte("01234567890123456789012345678901")}
	h, err := s.Create(testHelper("tg:1", Meal), 5)
	if err != nil {
		t.Fatal(err)
	}
	if h.ID == "" || h.Slug == "" {
		t.Fatalf("missing id/slug: %+v", h)
	}
	if len(h.Entries) != 0 {
		t.Fatal("a freshly created helper must have an empty journal")
	}
}

func TestCreateRejectsUnknownKind(t *testing.T) {
	s := &Store{path: t.TempDir() + "/helpers.json", key: []byte("01234567890123456789012345678901")}
	h := testHelper("tg:1", "weird")
	if _, err := s.Create(h, 5); err == nil {
		t.Fatal("expected an error for an unknown kind")
	}
}

func TestCreateEnforcesPerUserLimit(t *testing.T) {
	s := &Store{path: t.TempDir() + "/helpers.json", key: []byte("01234567890123456789012345678901")}
	for i := 0; i < 2; i++ {
		if _, err := s.Create(testHelper("tg:1", Meal), 2); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.Create(testHelper("tg:1", Meal), 2); err == nil {
		t.Fatal("expected the per-user limit to be enforced")
	}
	// A different owner is unaffected by tg:1's limit.
	if _, err := s.Create(testHelper("tg:2", Meal), 2); err != nil {
		t.Fatal(err)
	}
}

func TestListOnlyReturnsOwnersHelpersOldestFirst(t *testing.T) {
	s := &Store{path: t.TempDir() + "/helpers.json", key: []byte("01234567890123456789012345678901")}
	first, err := s.Create(testHelper("tg:1", Meal), 5)
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Millisecond)
	second := testHelper("tg:1", Gym)
	second.CreatedAt = first.CreatedAt.Add(time.Minute)
	second, err = s.Create(second, 5)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Create(testHelper("tg:2", Meal), 5); err != nil {
		t.Fatal(err)
	}
	got := s.List("tg:1")
	if len(got) != 2 || got[0].ID != first.ID || got[1].ID != second.ID {
		t.Fatalf("list = %+v", got)
	}
}

func TestGetScopedToOwner(t *testing.T) {
	s := &Store{path: t.TempDir() + "/helpers.json", key: []byte("01234567890123456789012345678901")}
	h, err := s.Create(testHelper("tg:1", Meal), 5)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Get("tg:2", h.ID); ok {
		t.Fatal("a helper must not be visible to a different owner")
	}
	if _, ok := s.Get("tg:1", h.ID); !ok {
		t.Fatal("owner should find their own helper")
	}
}

func TestFindBySlugIgnoresOwner(t *testing.T) {
	s := &Store{path: t.TempDir() + "/helpers.json", key: []byte("01234567890123456789012345678901")}
	h, err := s.Create(testHelper("tg:1", Meal), 5)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := s.FindBySlug(h.Slug)
	if !ok || got.ID != h.ID {
		t.Fatalf("FindBySlug = %+v, %v", got, ok)
	}
	if _, ok := s.FindBySlug("does-not-exist"); ok {
		t.Fatal("unknown slug must not resolve")
	}
}

func TestSetPausedAndDelete(t *testing.T) {
	s := &Store{path: t.TempDir() + "/helpers.json", key: []byte("01234567890123456789012345678901")}
	h, err := s.Create(testHelper("tg:1", Meal), 5)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.SetPaused("tg:1", h.ID, true); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Get("tg:1", h.ID)
	if !got.Paused {
		t.Fatal("helper should now be paused")
	}
	if err := s.Delete("tg:1", h.ID); err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Get("tg:1", h.ID); ok {
		t.Fatal("deleted helper should no longer be found")
	}
	if err := s.Delete("tg:1", h.ID); err == nil {
		t.Fatal("deleting twice should fail")
	}
}

func TestPersistsAcrossOpen(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	h, err := s.Create(testHelper("tg:1", Meal), 5)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.AddEntry("tg:1", h.ID, "съел борщ", false, time.Now()); err != nil {
		t.Fatal(err)
	}
	s2, err := Open(dir, []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	got, ok := s2.Get("tg:1", h.ID)
	if !ok || len(got.Entries) != 1 {
		t.Fatalf("helper did not survive reopening the store: %+v, ok=%v", got, ok)
	}
}
