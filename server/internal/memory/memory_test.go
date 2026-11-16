package memory

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeEmbedder struct{}

func (fakeEmbedder) Embed(_ context.Context, texts []string) ([][]float32, error) {
	out := make([][]float32, len(texts))
	for i, text := range texts {
		text = strings.ToLower(text)
		switch {
		case strings.Contains(text, "мам") || strings.Contains(text, "сюрприз"):
			out[i] = []float32{1, 0}
		case strings.Contains(text, "ремонт") || strings.Contains(text, "мастер") || strings.Contains(text, "абая"):
			out[i] = []float32{0, 1}
		default:
			out[i] = []float32{0, 0}
		}
	}
	return out, nil
}

func testStore(t *testing.T, days int) (*Store, time.Time) {
	t.Helper()
	s, err := Open(t.TempDir(), []byte("01234567890123456789012345678901"), days, fakeEmbedder{})
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	return s, now
}

func TestIndexSearchesByMeaningAndKeywordsPerUser(t *testing.T) {
	s, now := testStore(t, 365)
	if err := s.Index(context.Background(), "tg:one", "telegram", Record{Role: "user", Text: "Маме на день рождения хочу подарить билеты в театр.", At: now}, Record{Role: "assistant", Text: "Запомнила идею про театр.", At: now}); err != nil {
		t.Fatal(err)
	}
	if err := s.Index(context.Background(), "tg:two", "telegram", Record{Role: "user", Text: "Адрес мастера по ремонту: Абая 10.", At: now}); err != nil {
		t.Fatal(err)
	}
	got, err := s.Search(context.Background(), "tg:one", "какой сюрприз для мамы я хотел?", time.Time{}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || !strings.Contains(got[0].Text, "театр") || got[0].Channel != "telegram" || !got[0].At.Equal(now) {
		t.Fatalf("semantic search = %#v", got)
	}
	got, err = s.Search(context.Background(), "tg:one", "мастера Абая", time.Time{}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Fatalf("another user leaked into result: %#v", got)
	}
}

func TestMemoryEncryptedAndForgetRemovesSourceIndex(t *testing.T) {
	s, now := testStore(t, 365)
	source := "Мой секретный адрес: проспект Мира 12"
	if err := s.Index(context.Background(), "tg:one", "telegram", Record{Role: "user", Text: source, At: now}); err != nil {
		t.Fatal(err)
	}
	if err := s.Remember("tg:one", "живу на проспекте Мира 12", source, now); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(filepath.Dir(s.path), "memory.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "секретный адрес") || strings.Contains(string(raw), "проспекте Мира") {
		t.Fatalf("plaintext memory on disk: %s", raw)
	}
	forgot, err := s.Forget("tg:one", "живу на проспекте Мира 12")
	if err != nil || !forgot {
		t.Fatalf("forget = %v, %v", forgot, err)
	}
	got, err := s.Search(context.Background(), "tg:one", "Мира", time.Time{}, 5)
	if err != nil || len(got) != 0 || len(s.Facts("tg:one")) != 0 {
		t.Fatalf("forget left data: results=%#v facts=%#v err=%v", got, s.Facts("tg:one"), err)
	}
}

func TestRetentionAndForgetAllAreImmediate(t *testing.T) {
	s, now := testStore(t, 1)
	old := now.Add(-48 * time.Hour)
	if err := s.Index(context.Background(), "tg:old", "telegram", Record{Role: "user", Text: "старый секрет", At: old}); err != nil {
		t.Fatal(err)
	}
	if err := s.Remember("tg:old", "старый факт", "старый секрет", old); err != nil {
		t.Fatal(err)
	}
	if got, err := s.Search(context.Background(), "tg:old", "секрет", time.Time{}, 5); err != nil || len(got) != 0 || len(s.Facts("tg:old")) != 0 {
		t.Fatalf("TTL = results=%#v facts=%#v err=%v", got, s.Facts("tg:old"), err)
	}
	if err := s.Index(context.Background(), "tg:one", "telegram", Record{Role: "user", Text: "нужно забыть", At: now}); err != nil {
		t.Fatal(err)
	}
	if err := s.Index(context.Background(), "tg:two", "telegram", Record{Role: "user", Text: "чужая память", At: now}); err != nil {
		t.Fatal(err)
	}
	if err := s.ForgetAll("tg:one"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Search(context.Background(), "tg:one", "забыть", time.Time{}, 5); len(got) != 0 {
		t.Fatalf("forget all left user data: %#v", got)
	}
	if got, _ := s.Search(context.Background(), "tg:two", "чужая", time.Time{}, 5); len(got) != 1 {
		t.Fatalf("forget all touched another user: %#v", got)
	}
}

func TestChunksStayNearConfiguredLimit(t *testing.T) {
	text := strings.Repeat("слово ", 400)
	chunks := makeChunks([]Record{{Role: "user", Text: text}})
	if len(chunks) < 2 {
		t.Fatal("long text was not chunked")
	}
	for _, chunk := range chunks {
		if n := len([]rune(chunk)); n > maxChunkRunes {
			t.Fatalf("chunk length = %d", n)
		}
	}
}
