package business

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

var testKey = []byte("01234567890123456789012345678901")

func openTestStore(t *testing.T) *Store {
	t.Helper()
	s, err := Open(t.TempDir(), 7, testKey)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestMessagesAndDraftsExpireAfterTTL(t *testing.T) {
	s := openTestStore(t)
	now := time.Date(2026, 11, 16, 15, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	if err := s.UpsertConnection(Connection{ID: "c1", UserID: 1, UserChatID: 1, Enabled: true, CreatedAt: now}); err != nil {
		t.Fatal(err)
	}
	old := now.AddDate(0, 0, -8)
	if err := s.PutMessage(Message{ID: 10, ConnectionID: "c1", ChatID: 20, Text: "секрет", At: old}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveDraft(Draft{OwnerID: 1, ConnectionID: "c1", ChatID: 20, Text: "ответ", CreatedAt: old}); err != nil {
		t.Fatal(err)
	}
	if err := s.Cleanup(); err != nil {
		t.Fatal(err)
	}
	if got := s.History("c1", 20, 10); len(got) != 0 {
		t.Fatalf("expired history = %#v", got)
	}
	if got := s.PendingDrafts(1, false); len(got) != 0 {
		t.Fatalf("expired drafts = %#v", got)
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "секрет") || strings.Contains(string(raw), "ответ") {
		t.Fatalf("expired content stayed on disk: %s", raw)
	}
}

func TestClaimDraftIsOwnerOnlyAndIdempotent(t *testing.T) {
	s := openTestStore(t)
	d, err := s.SaveDraft(Draft{OwnerID: 1, ConnectionID: "c1", ChatID: 20, Text: "Привет"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimDraft(d.ID, 2); err == nil {
		t.Fatal("another owner claimed draft")
	}
	if _, err := s.ClaimDraft(d.ID, 1); err != nil {
		t.Fatal(err)
	}
	if _, err := s.ClaimDraft(d.ID, 1); err == nil {
		t.Fatal("draft was claimed twice")
	}
}

func TestBusinessJSONEncryptsMessagesAndDrafts(t *testing.T) {
	s := openTestStore(t)
	if err := s.UpsertConnection(Connection{ID: "c1", UserID: 1, Enabled: true}); err != nil {
		t.Fatal(err)
	}
	if err := s.PutMessage(Message{ID: 10, ConnectionID: "c1", ChatID: 2, Text: "чужой секрет"}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.SaveDraft(Draft{OwnerID: 1, ConnectionID: "c1", ChatID: 2, Text: "мой черновик"}); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(s.path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "чужой секрет") || strings.Contains(string(raw), "мой черновик") {
		t.Fatalf("business.json contains plaintext: %s", raw)
	}
	reopened, err := Open(filepath.Dir(s.path), 7, testKey)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.History("c1", 2, 10); len(got) != 1 || got[0].Text != "чужой секрет" {
		t.Fatalf("decrypted history = %#v", got)
	}
}
