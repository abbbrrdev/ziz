package twogis

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestMeteredCachesCountsAndStopsAtLimit(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Write([]byte(`{"meta":{"code":200},"result":{"items":[{"id":"1_a","name":"Тәп-Тәтті","address_name":"Мангилик Ел, 55","point":{"lat":51.13,"lon":71.43}}]}}`))
	}))
	defer srv.Close()
	var logs bytes.Buffer
	path := filepath.Join(t.TempDir(), "twogis-cache.json")
	secret := bytes.Repeat([]byte{3}, 32)
	now := time.Date(2026, 12, 4, 12, 0, 0, 0, time.UTC)
	m := NewMetered("demo-key-SECRET", path, secret, 5, slog.New(slog.NewTextHandler(&logs, nil)))
	m.Client.BaseURL = srv.URL
	m.Now = func() time.Time { return now }
	ctx := context.Background()

	for i := 0; i < 3; i++ { // the same question: one request, then the cache
		ps, err := m.Search(ctx, "Тәп-Тәтті", 51.13, 71.43, 30000, 10, now)
		if err != nil || len(ps) != 1 || ps[0].Address != "Мангилик Ел, 55" {
			t.Fatalf("search: %v %v", ps, err)
		}
	}
	if calls.Load() != 1 || m.RequestsMonth() != 1 {
		t.Fatalf("calls %d, counter %d", calls.Load(), m.RequestsMonth())
	}
	for _, q := range []string{"a", "b", "c", "d"} {
		if _, err := m.Search(ctx, q, 51.13, 71.43, 30000, 10, now); err != nil {
			t.Fatal(err)
		}
	}
	if !strings.Contains(logs.String(), "80%") {
		t.Fatalf("no 80%% warning: %s", logs.String())
	}
	if _, err := m.Search(ctx, "e", 51.13, 71.43, 30000, 10, now); !errors.Is(err, ErrLimit) || calls.Load() != 5 {
		t.Fatalf("limit: %v, calls %d", err, calls.Load())
	}
	raw, _ := os.ReadFile(path)
	if bytes.Contains(raw, []byte("Тәп")) || bytes.Contains(raw, []byte("Мангилик")) || strings.Contains(logs.String(), "SECRET") {
		t.Fatal("cache must be encrypted and the key never logged")
	}

	// Restart: counter and cache survive; a new month resets the counter.
	m2 := NewMetered("demo-key-SECRET", path, secret, 5, nil)
	m2.Client.BaseURL = srv.URL
	m2.Now = func() time.Time { return now.Add(time.Hour) }
	if m2.RequestsMonth() != 5 {
		t.Fatalf("counter after restart %d", m2.RequestsMonth())
	}
	if _, err := m2.Search(ctx, "Тәп-Тәтті", 51.13, 71.43, 30000, 10, now); err != nil || calls.Load() != 5 {
		t.Fatalf("cache after restart: %v, calls %d", err, calls.Load())
	}
	m2.Now = func() time.Time { return time.Date(2027, 1, 2, 0, 0, 0, 0, time.UTC) }
	if m2.RequestsMonth() != 0 {
		t.Fatal("counter not reset in a new month")
	}
}

func TestMeteredWithoutKeyIsNil(t *testing.T) {
	var m *Metered = NewMetered("", "", nil, 0, nil)
	if m != nil || m.RequestsMonth() != 0 {
		t.Fatal("no key → nil, zero requests")
	}
	if _, err := m.Search(context.Background(), "x", 0, 0, 0, 1, time.Now()); !errors.Is(err, ErrNoKey) {
		t.Fatal(err)
	}
}
