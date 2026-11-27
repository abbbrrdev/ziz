package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/statements"
)

func TestStatementManagerStoresOnlyAfterExplicitConsent(t *testing.T) {
	dir := t.TempDir()
	store, err := statements.Open(dir, []byte("01234567890123456789012345678901"))
	if err != nil {
		t.Fatal(err)
	}
	manager := newStatementManager(store, time.UTC)
	manager.now = func() time.Time { return time.Date(2026, 2, 15, 12, 0, 0, 0, time.UTC) }
	wa := &fakeChannel{}
	r := router{plugins: []Channel{wa}}
	pdf := []byte("%PDF-1.4\nstream\nBT\n(01.01.2026 Netflix -3 990,00 KZT) Tj\n(01.02.2026 Netflix -3 990,00 KZT) Tj\nET\nendstream\n%%EOF")

	manager.incoming(context.Background(), r, "wa:1", pdf)
	if len(wa.sent) != 1 || !strings.Contains(wa.sent[0], "Netflix") || !strings.Contains(wa.sent[0], "запомни подписки") {
		t.Fatalf("analysis reply = %#v", wa.sent)
	}
	if _, err := os.Stat(filepath.Join(dir, "statements.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("source report persisted before consent: %v", err)
	}
	if manager.HandleText(context.Background(), r, "wa:1", "да") {
		t.Fatal("bare affirmative must not save a statement summary")
	}
	if got := store.List("wa:1"); len(got) != 0 {
		t.Fatalf("summary stored without explicit consent: %#v", got)
	}
	if !manager.HandleText(context.Background(), r, "wa:1", "да, запомни подписки") {
		t.Fatal("explicit consent was not handled")
	}
	if got := store.List("wa:1"); len(got) != 1 || got[0].Name != "Netflix" {
		t.Fatalf("stored subscriptions = %#v", got)
	}
}

func TestStatementPDFRecognition(t *testing.T) {
	for _, tc := range []struct {
		mime, name string
		want       bool
	}{
		{"application/pdf", "statement", true},
		{"application/octet-stream", "kaspi.PDF", true},
		{"image/png", "statement.png", false},
	} {
		if got := isStatementPDF(tc.mime, tc.name); got != tc.want {
			t.Fatalf("isStatementPDF(%q, %q) = %v, want %v", tc.mime, tc.name, got, tc.want)
		}
	}
}
