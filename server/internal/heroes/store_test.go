package heroes

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func TestStoreIsolationAndModeration(t *testing.T) {
	dir := t.TempDir()
	key := bytes.Repeat([]byte{7}, 32)
	s, err := OpenStore(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	h, err := s.Create("alice", Hero{Name: "secret name", Bio: "private bio", Visibility: "all", WritesFirst: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := s.Get("bob", h.ID); ok {
		t.Fatal("pending hero visible")
	}
	if err = s.SetPublication("alice", h.ID, "approved", h.Revision); err != nil {
		t.Fatal(err)
	}
	if err = s.AppendMessage("bob", h.ID, Message{Role: "user", Text: "secret message"}); err != nil {
		t.Fatal(err)
	}
	if err = s.AppendMessage("alice", h.ID, Message{Role: "user", Text: "owner message"}); err != nil {
		t.Fatal(err)
	}
	history, err := s.History("bob", h.ID)
	if err != nil || len(history) != 1 || history[0].Text != "secret message" {
		t.Fatal(history, err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "mobile", "heroes.json.enc"))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"secret name", "secret message", "alice"} {
		if bytes.Contains(raw, []byte(secret)) {
			t.Fatal("plaintext leaked")
		}
	}
	s, err = OpenStore(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	h, ok := s.Get("alice", h.ID)
	if !ok || h.Owner != "alice" {
		t.Fatal("owner lost")
	}
	b, _ := json.Marshal(h)
	if bytes.Contains(b, []byte("alice")) {
		t.Fatal("owner exposed")
	}
	if err = s.SetPublication("alice", h.ID, "approved", h.Revision); err != ErrRevision {
		t.Fatal(err)
	}
	h.Name = "updated"
	h, err = s.Update("alice", h.ID, h)
	if err != nil {
		t.Fatal(err)
	}
	if _, ok = s.Get("bob", h.ID); ok {
		t.Fatal("edited hero visible")
	}
	if err = s.SetPublication("alice", h.ID, "approved", h.Revision-1); err != ErrRevision {
		t.Fatal(err)
	}
	if _, err = OpenStore(dir, bytes.Repeat([]byte{8}, 32)); err == nil {
		t.Fatal("wrong key accepted")
	}
	if ok, err := s.Delete("bob", h.ID); ok || err != nil {
		t.Fatal(ok, err)
	}
	if _, err = s.DeleteOwner("alice"); err != nil {
		t.Fatal(err)
	}
	if _, ok = s.Get("alice", h.ID); ok {
		t.Fatal("delete failed")
	}
}
func TestInitiative(t *testing.T) {
	s, err := OpenStore(t.TempDir(), bytes.Repeat([]byte{1}, 32))
	if err != nil {
		t.Fatal(err)
	}
	loc, err := time.LoadLocation("Asia/Almaty")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 2, 10, 0, 0, 0, loc)
	s.SetClock(func() time.Time { return now })
	h, err := s.Create("a", Hero{Name: "h", Visibility: "me", WritesFirst: true})
	if err != nil {
		t.Fatal(err)
	}
	if yes, err := s.AllowInitiative("a", h.ID, now.Add(-8*24*time.Hour)); err != nil || yes {
		t.Fatal(yes, err)
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	count := 0
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			yes, e := s.AllowInitiative("a", h.ID, now)
			if e != nil {
				t.Error(e)
			}
			if yes {
				mu.Lock()
				count++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	if count != 1 {
		t.Fatal(count)
	}
	now = now.Add(24 * time.Hour)
	if err = s.SetInitiative("a", h.ID, false); err != nil {
		t.Fatal(err)
	}
	if yes, _ := s.AllowInitiative("a", h.ID, now); yes {
		t.Fatal("disabled")
	}
	if err = s.SetInitiative("a", h.ID, true); err != nil {
		t.Fatal(err)
	}
	now = time.Date(2026, 1, 4, 21, 0, 0, 0, loc)
	if yes, _ := s.AllowInitiative("a", h.ID, now); yes {
		t.Fatal("outside window")
	}
	now = time.Date(2026, 1, 5, 9, 59, 0, 0, loc)
	if yes, _ := s.AllowInitiative("a", h.ID, now); yes {
		t.Fatal("outside window")
	}
	now = now.Add(time.Minute)
	if yes, err := s.AllowInitiative("a", h.ID, now); err != nil || !yes {
		t.Fatal(yes, err)
	}
}

func TestInitiativeLimitAcrossViewersSurvivesRestart(t *testing.T) {
	dir := t.TempDir()
	key := bytes.Repeat([]byte{2}, 32)
	s, err := OpenStore(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	loc, err := time.LoadLocation("Asia/Almaty")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 1, 2, 12, 0, 0, 0, loc)
	s.SetClock(func() time.Time { return now })
	h, err := s.Create("owner", Hero{Name: "Hero", Visibility: "all", WritesFirst: true})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SetPublication("owner", h.ID, "approved", h.Revision); err != nil {
		t.Fatal(err)
	}
	for _, v := range []string{"alice", "bob"} {
		if err = s.AppendMessage(v, h.ID, Message{Role: "user", Text: "hello"}); err != nil {
			t.Fatal(err)
		}
	}
	if yes, err := s.AllowInitiative("alice", h.ID, now); err != nil || !yes {
		t.Fatal(yes, err)
	}
	if yes, err := s.AllowInitiative("bob", h.ID, now); err != nil || yes {
		t.Fatal("second viewer allowed", yes, err)
	}
	s, err = OpenStore(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	s.SetClock(func() time.Time { return now })
	if yes, err := s.AllowInitiative("bob", h.ID, now); err != nil || yes {
		t.Fatal("limit lost after restart", yes, err)
	}
	h, ok := s.Get("owner", h.ID)
	if !ok {
		t.Fatal("hero missing")
	}
	h.Name = "new name"
	h, err = s.Update("owner", h.ID, h)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.SetPublication("owner", h.ID, "approved", h.Revision); err != nil {
		t.Fatal(err)
	}
	if yes, err := s.AllowInitiative("bob", h.ID, now); err != nil || yes {
		t.Fatal("limit lost after edit", yes, err)
	}
	now = now.Add(24 * time.Hour)
	if yes, err := s.AllowInitiative("bob", h.ID, now.Add(-24*time.Hour)); err != nil || !yes {
		t.Fatal("next day blocked", yes, err)
	}
}

func TestLegacyFriendsBecomesPrivate(t *testing.T) {
	dir := t.TempDir()
	key := bytes.Repeat([]byte{3}, 32)
	s, err := OpenStore(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	h, err := s.Create("alice", Hero{Name: "legacy", Visibility: "me"})
	if err != nil {
		t.Fatal(err)
	}
	d := s.clone()
	legacy := d.Heroes[h.ID]
	legacy.Hero.Visibility = "friends"
	legacy.Hero.PublicationStatus = "approved"
	d.Heroes[h.ID] = legacy
	if err := s.save(d); err != nil {
		t.Fatal(err)
	}
	s, err = OpenStore(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := s.Get("alice", h.ID)
	if !ok || got.Visibility != "me" {
		t.Fatalf("legacy hero: %+v, %v", got, ok)
	}
	if _, ok := s.Get("bob", h.ID); ok {
		t.Fatal("legacy hero visible to another user")
	}
	if _, err := s.Update("alice", h.ID, got); err != nil {
		t.Fatal(err)
	}
	s, err = OpenStore(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	if s.d.Heroes[h.ID].Hero.Visibility != "me" {
		t.Fatal("legacy visibility not persisted")
	}
	if _, err := s.Create("alice", Hero{Name: "invalid", Visibility: "friends"}); err != ErrInvalid {
		t.Fatalf("create: %v", err)
	}
	got.Visibility = "friends"
	if _, err := s.Update("alice", h.ID, got); err != ErrInvalid {
		t.Fatalf("update: %v", err)
	}
}
