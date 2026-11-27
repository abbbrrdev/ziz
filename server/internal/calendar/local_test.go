package calendar

import (
	"context"
	"testing"
	"time"
)

func TestStoreCreateListUpdateDelete(t *testing.T) {
	st, err := OpenStore(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 11, 13, 19, 0, 0, 0, time.UTC)
	e, err := st.Create("tg:1", Event{Title: "Ужин", Start: start, End: start.Add(2 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	if e.ID == "" {
		t.Fatal("expected an assigned id")
	}

	got := st.List("tg:1", start.Add(-time.Hour), start.Add(time.Hour))
	if len(got) != 1 || got[0].Title != "Ужин" {
		t.Fatalf("%+v", got)
	}
	if got := st.List("tg:1", start.Add(3*time.Hour), start.Add(4*time.Hour)); len(got) != 0 {
		t.Fatalf("outside range should be empty, got %+v", got)
	}
	if got := st.List("tg:2", start.Add(-time.Hour), start.Add(time.Hour)); len(got) != 0 {
		t.Fatalf("another handle must not see it: %+v", got)
	}

	e.Title = "Ужин с Даной"
	e2, err := st.Update("tg:1", e)
	if err != nil {
		t.Fatal(err)
	}
	if e2.Title != "Ужин с Даной" {
		t.Fatalf("%+v", e2)
	}

	if err := st.Delete("tg:1", e.ID); err != nil {
		t.Fatal(err)
	}
	if got := st.List("tg:1", start.Add(-time.Hour), start.Add(time.Hour)); len(got) != 0 {
		t.Fatalf("deleted event still present: %+v", got)
	}
	if err := st.Delete("tg:1", e.ID); err == nil {
		t.Fatal("deleting twice should error")
	}
}

func TestStoreGet(t *testing.T) {
	st, _ := OpenStore(t.TempDir(), testKey)
	start := time.Date(2026, 11, 13, 19, 0, 0, 0, time.UTC)
	e, err := st.Create("tg:1", Event{Title: "Ужин", Start: start, End: start.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	got, err := st.Get("tg:1", e.ID)
	if err != nil || got.Title != "Ужин" {
		t.Fatalf("got=%+v err=%v", got, err)
	}
	if _, err := st.Get("tg:1", "nope"); err == nil {
		t.Fatal("expected error for unknown id")
	}
	if _, err := st.Get("tg:2", e.ID); err == nil {
		t.Fatal("another handle must not see it")
	}
}

func TestStoreRejectsBadRange(t *testing.T) {
	st, _ := OpenStore(t.TempDir(), testKey)
	now := time.Now()
	if _, err := st.Create("tg:1", Event{Start: now, End: now.Add(-time.Hour)}); err == nil {
		t.Fatal("end before start must error")
	}
}

func TestStorePersists(t *testing.T) {
	dir := t.TempDir()
	st, _ := OpenStore(dir, testKey)
	start := time.Date(2026, 11, 13, 19, 0, 0, 0, time.UTC)
	if _, err := st.Create("tg:1", Event{Title: "Стрижка", Start: start, End: start.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}

	st2, err := OpenStore(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	if got := st2.List("tg:1", start.Add(-time.Hour), start.Add(2*time.Hour)); len(got) != 1 || got[0].Title != "Стрижка" {
		t.Fatalf("%+v", got)
	}
}

func TestTokenStableAndResolvable(t *testing.T) {
	st, _ := OpenStore(t.TempDir(), testKey)
	tok1, err := st.Token("tg:1")
	if err != nil || len(tok1) < 32 {
		t.Fatalf("tok=%q err=%v", tok1, err)
	}
	tok2, err := st.Token("tg:1")
	if err != nil || tok2 != tok1 {
		t.Fatalf("token should be stable across calls, got %q and %q", tok1, tok2)
	}
	handle, ok := st.HandleForToken(tok1)
	if !ok || handle != "tg:1" {
		t.Fatalf("handle=%q ok=%v", handle, ok)
	}
	if _, ok := st.HandleForToken("not-a-real-token"); ok {
		t.Fatal("unknown token should not resolve")
	}

	tokOther, _ := st.Token("tg:2")
	if tokOther == tok1 {
		t.Fatal("tokens for different handles must differ")
	}
}

func TestLocalProvider(t *testing.T) {
	st, _ := OpenStore(t.TempDir(), testKey)
	p := localProvider{store: st, handle: "tg:1"}
	ctx := context.Background()
	start := time.Date(2026, 11, 13, 10, 0, 0, 0, time.UTC)

	e, err := p.Create(ctx, Event{Title: "A", Start: start, End: start.Add(time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	busy, err := p.FreeBusy(ctx, start.Add(-time.Hour), start.Add(2*time.Hour))
	if err != nil || len(busy) != 1 {
		t.Fatalf("busy=%+v err=%v", busy, err)
	}
	list, err := p.List(ctx, start.Add(-time.Hour), start.Add(2*time.Hour))
	if err != nil || len(list) != 1 {
		t.Fatalf("list=%+v err=%v", list, err)
	}
	if err := p.Delete(ctx, e.ID); err != nil {
		t.Fatal(err)
	}
}
