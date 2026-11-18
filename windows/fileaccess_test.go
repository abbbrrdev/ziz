//go:build windows

package main

import (
	"os"
	"path/filepath"
	"testing"
)

// Задача 46 (документы по образцу): fileMatchTier must agree with
// macos/Sources/Ziz/FileAccess.swift's — these are the pure, no-
// filesystem parts, testable without touching real folders.
func TestFileMatchTier(t *testing.T) {
	for _, tt := range []struct {
		query, candidate string
		want             int
	}{
		{"служебка пример", normalizeFileName("Служебка Пример.docx"), 3},
		{"счёт", normalizeFileName("Счёт на оплату №145.pdf"), 2},
		{"счёт на оплату №145 от компании", normalizeFileName("Счёт на оплату №145.pdf"), 2},
		{"пример отчёта служебка", normalizeFileName("Служебка пример.docx"), 1},
		{"служебка пример", normalizeFileName("Отпуск 2026.pdf"), 0},
		// задача 46 доводка round 2 п.4: speech recognition garbles file
		// names — a hyphen for a space, and ё dropped.
		{"служебка-пример", normalizeFileName("Служебка пример.docx"), 3},
		{"счет на оплату", normalizeFileName("Счёт на оплату.pdf"), 3},
	} {
		if got := fileMatchTier(tt.query, tt.candidate); got != tt.want {
			t.Errorf("fileMatchTier(%q, %q) = %d, want %d", tt.query, tt.candidate, got, tt.want)
		}
	}
}

func TestNormalizeFileName(t *testing.T) {
	if got := normalizeFileName("Служебка_пример.DOCX"); got != "служебка пример" {
		t.Errorf("normalizeFileName = %q", got)
	}
}

func TestNormalizeFileNameFoldsYo(t *testing.T) {
	if got := normalizeFileName("Счёт на оплату.pdf"); got != "счет на оплату" {
		t.Errorf("normalizeFileName = %q, want ё folded to е", got)
	}
}

// задача 46 доводка п.6: write_file must never overwrite an existing file
// — it should fall back to "name (2).ext", then "(3)", etc.
func TestUniqueDestinationAppendsCounterInsteadOfOverwriting(t *testing.T) {
	dir := t.TempDir()

	first := uniqueDestination(dir, "Служебка.docx")
	if filepath.Base(first) != "Служебка.docx" {
		t.Fatalf("first = %q", first)
	}
	if err := os.WriteFile(first, []byte("1"), 0o644); err != nil {
		t.Fatal(err)
	}

	second := uniqueDestination(dir, "Служебка.docx")
	if filepath.Base(second) != "Служебка (2).docx" {
		t.Fatalf("second = %q", second)
	}
	if err := os.WriteFile(second, []byte("2"), 0o644); err != nil {
		t.Fatal(err)
	}

	third := uniqueDestination(dir, "Служебка.docx")
	if filepath.Base(third) != "Служебка (3).docx" {
		t.Fatalf("third = %q", third)
	}
}
