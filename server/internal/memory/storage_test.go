package memory

import (
	"context"
	"errors"
	"math"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/crypt"
)

type oldEntry struct {
	ID      string    `json:"id"`
	Text    string    `json:"text"`
	At      time.Time `json:"at"`
	Channel string    `json:"channel"`
	Vector  []float32 `json:"vector,omitempty"`
}

type oldUserMemory struct {
	Entries []oldEntry `json:"entries,omitempty"`
	Facts   []Fact     `json:"facts,omitempty"`
}

type oldMemoryFile struct {
	Version int                      `json:"version"`
	Users   map[string]oldUserMemory `json:"users"`
}

func writeLegacyMemory(t *testing.T, dir string, users map[string]oldUserMemory) int {
	t.Helper()
	key := []byte("01234567890123456789012345678901")
	plain, err := jsonMarshal(oldMemoryFile{Version: 1, Users: users})
	if err != nil {
		t.Fatal(err)
	}
	ciphertext, err := crypt.Encrypt(key, plain)
	if err != nil {
		t.Fatal(err)
	}
	b, err := jsonMarshal(encryptedState{Version: 1, Ciphertext: ciphertext})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(legacyMemoryPath(dir), b, 0o600); err != nil {
		t.Fatal(err)
	}
	return len(b)
}

type denseEmbedder struct{}

func (denseEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for n, text := range texts {
		if strings.Contains(text, "поисковый запрос") {
			out[n] = denseVector(0)
			continue
		}
		for i := 0; i < 10; i++ {
			if strings.Contains(text, "запись-"+strconv.Itoa(i)) {
				out[n] = denseVector(i)
				break
			}
		}
	}
	return out, nil
}

func denseVector(rank int) []float32 {
	v := make([]float32, 1024)
	var norm float64
	for i := range v {
		base := math.Sin(float64(i+1)*0.173) + math.Cos(float64(i+1)*0.071)
		noise := math.Sin(float64(i+1) * 0.419)
		v[i] = float32(base + float64(rank)*0.075*noise)
		norm += float64(v[i]) * float64(v[i])
	}
	scale := float32(1 / math.Sqrt(norm))
	for i := range v {
		v[i] *= scale
	}
	return v
}

func TestCompactVectorsKeepTopFiveAndShrinkDisk(t *testing.T) {
	dir := t.TempDir()
	key := []byte("01234567890123456789012345678901")
	s, err := Open(dir, key, 365, denseEmbedder{})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)
	for i := 0; i < 10; i++ {
		text := "запись-" + strconv.Itoa(i)
		if err := s.Index(context.Background(), "tg:one", "telegram", Record{Role: "user", Text: text, At: now.Add(time.Duration(i) * time.Minute)}); err != nil {
			t.Fatal(err)
		}
	}
	want, err := s.Search(context.Background(), "tg:one", "поисковый запрос", time.Time{}, 5)
	if err != nil || len(want) != 5 {
		t.Fatalf("original top-5 = %#v, %v", want, err)
	}

	legacyUsers := map[string]oldUserMemory{"tg:one": {}}
	for i := 0; i < 10; i++ {
		legacyUsers["tg:one"] = oldUserMemory{Entries: append(legacyUsers["tg:one"].Entries, oldEntry{
			ID: "legacy-" + strconv.Itoa(i), Text: "запись-" + strconv.Itoa(i), At: now, Channel: "telegram", Vector: denseVector(i),
		})}
	}
	legacyBytes := writeLegacyMemory(t, t.TempDir(), legacyUsers)
	if got := s.DiskBytes(); got*5 >= int64(legacyBytes) {
		t.Fatalf("compact disk = %d, legacy disk = %d; want at least 5x smaller", got, legacyBytes)
	}

	reopened, err := Open(dir, key, 365, denseEmbedder{})
	if err != nil {
		t.Fatal(err)
	}
	got, err := reopened.Search(context.Background(), "tg:one", "поисковый запрос", time.Time{}, 5)
	if err != nil || len(got) != len(want) {
		t.Fatalf("quantized top-5 = %#v, %v", got, err)
	}
	for i := range want {
		if got[i].Text != want[i].Text {
			t.Fatalf("top-5 changed at %d: got %q, want %q", i, got[i].Text, want[i].Text)
		}
	}
}

func TestOpenMigratesSharedMemoryAndIsolatesUserFiles(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 17, 12, 0, 0, 0, time.UTC)
	writeLegacyMemory(t, dir, map[string]oldUserMemory{
		"tg:one": {Entries: []oldEntry{{ID: "one", Text: "адрес первого пользователя", At: now, Channel: "telegram", Vector: []float32{1, 0}}}},
		"tg:two": {Entries: []oldEntry{{ID: "two", Text: "адрес второго пользователя", At: now, Channel: "telegram", Vector: []float32{0, 1}}}},
	})
	key := []byte("01234567890123456789012345678901")
	s, err := Open(dir, key, 365, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(legacyMemoryPath(dir)); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("legacy common file was not removed: %v", err)
	}
	if s.pathFor("tg:one") == s.pathFor("tg:two") {
		t.Fatal("different users share a memory path")
	}
	before, err := os.ReadFile(s.pathFor("tg:two"))
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Remember("tg:one", "предпочитаю чай", "сообщение", now); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(s.pathFor("tg:two"))
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatal("writing one user rewrote another user's encrypted file")
	}
	got, err := s.Search(context.Background(), "tg:two", "второго", time.Time{}, 5)
	if err != nil || len(got) != 1 || !strings.Contains(got[0].Text, "второго") {
		t.Fatalf("migrated second user = %#v, %v", got, err)
	}
}

type temporarilyUnavailableEmbedder struct{ available bool }

func (e *temporarilyUnavailableEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	if !e.available {
		return nil, errors.New("ollama unavailable")
	}
	out := make([][]float32, len(texts))
	for i := range out {
		out[i] = []float32{1, 0}
	}
	return out, nil
}

func TestBackfillRetriesPendingVectors(t *testing.T) {
	embedder := &temporarilyUnavailableEmbedder{}
	s, err := Open(t.TempDir(), []byte("01234567890123456789012345678901"), 365, embedder)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Index(context.Background(), "tg:one", "telegram", Record{Role: "user", Text: "подарок маме", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	u, _, _, err := s.loadUserLocked(s.pathFor("tg:one"))
	s.mu.Unlock()
	if err != nil || len(u.Entries) != 1 || len(u.Entries[0].Vector) != 0 {
		t.Fatalf("unavailable embedding was not kept pending: %#v, %v", u, err)
	}
	embedder.available = true
	if err := s.Backfill(context.Background()); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	u, _, _, err = s.loadUserLocked(s.pathFor("tg:one"))
	s.mu.Unlock()
	if err != nil || len(u.Entries[0].Vector) == 0 {
		t.Fatalf("pending vector was not backfilled: %#v, %v", u, err)
	}
}

func TestQueuedIndexCannotRestoreForgottenMemory(t *testing.T) {
	s, err := Open(t.TempDir(), []byte("01234567890123456789012345678901"), 365, nil)
	if err != nil {
		t.Fatal(err)
	}
	generation := s.BeginIndex("tg:one")
	if err := s.ForgetAll("tg:one"); err != nil {
		t.Fatal(err)
	}
	if err := s.IndexIfCurrent(context.Background(), "tg:one", "telegram", generation, Record{Role: "user", Text: "старый секрет", At: time.Now()}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Search(context.Background(), "tg:one", "секрет", time.Time{}, 5); err != nil || len(got) != 0 {
		t.Fatalf("queued index restored forgotten data: %#v, %v", got, err)
	}
}
