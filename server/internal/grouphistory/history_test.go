package grouphistory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testKey() []byte { return []byte("01234567890123456789012345678901") }

func TestEnableAppendTTLAndEncryptedFiles(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, testKey(), 48)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	s.SetNow(func() time.Time { return now })
	if changed, err := s.Enable("tgg:parents"); err != nil || !changed {
		t.Fatalf("enable = %v, %v", changed, err)
	}
	if _, err := s.Append("tgg:parents", Entry{At: now.Add(-49 * time.Hour), AuthorID: "tg:1", AuthorName: "Аня", Text: "старое"}); err != nil {
		t.Fatal(err)
	}
	if entries, _, err := s.Messages("tgg:parents", time.Time{}); err != nil || len(entries) != 0 {
		t.Fatalf("expired entry was retained: %#v, %v", entries, err)
	}
	if _, err := s.Append("tgg:parents", Entry{At: now.Add(-time.Hour), AuthorID: "tg:2", AuthorName: "Бек", Text: "новое"}); err != nil {
		t.Fatal(err)
	}
	entries, enabled, err := s.Messages("tgg:parents", time.Time{})
	if err != nil || !enabled || len(entries) != 1 || entries[0].Text != "новое" {
		t.Fatalf("messages = %#v, %v, %v", entries, enabled, err)
	}
	files, err := os.ReadDir(filepath.Join(dir, "group_history"))
	if err != nil {
		t.Fatal(err)
	}
	for _, file := range files {
		b, err := os.ReadFile(filepath.Join(dir, "group_history", file.Name()))
		if err != nil {
			t.Fatal(err)
		}
		if strings.Contains(string(b), "новое") || strings.Contains(string(b), "parents") {
			t.Fatalf("plaintext leaked in %s: %q", file.Name(), b)
		}
	}
}

func TestForgetDeletesHistoryImmediately(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir, testKey(), 48)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Enable("wag:family"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Append("wag:family", Entry{AuthorID: "wa:1", Text: "секрет"}); err != nil {
		t.Fatal(err)
	}
	if changed, err := s.Disable("wag:family"); err != nil || !changed {
		t.Fatalf("disable = %v, %v", changed, err)
	}
	if entries, enabled, err := s.Messages("wag:family", time.Time{}); err != nil || enabled || len(entries) != 0 {
		t.Fatalf("messages after forget = %#v, %v, %v", entries, enabled, err)
	}
	if files, err := filepath.Glob(filepath.Join(dir, "group_history", "*.enc")); err != nil || len(files) != 1 { // only encrypted index remains
		t.Fatalf("files = %v, %v", files, err)
	}
}

func TestPurgeDeletesExpiredEntries(t *testing.T) {
	s, err := Open(t.TempDir(), testKey(), 2)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 16, 12, 0, 0, 0, time.UTC)
	s.SetNow(func() time.Time { return now })
	_, _ = s.Enable("img:family")
	_, _ = s.Append("img:family", Entry{At: now.Add(-time.Hour), AuthorID: "+7", Text: "живёт"})
	now = now.Add(3 * time.Hour)
	if err := s.Purge(); err != nil {
		t.Fatal(err)
	}
	if entries, _, err := s.Messages("img:family", time.Time{}); err != nil || len(entries) != 0 {
		t.Fatalf("entries = %#v, %v", entries, err)
	}
}

func TestGroupsForAuthorOnlyReturnsTheirRecordedGroups(t *testing.T) {
	s, err := Open(t.TempDir(), testKey(), 48)
	if err != nil {
		t.Fatal(err)
	}
	for _, groupID := range []string{"tgg:one", "tgg:two"} {
		if _, err := s.Enable(groupID); err != nil {
			t.Fatal(err)
		}
	}
	_, _ = s.Append("tgg:one", Entry{AuthorID: "tg:1", Text: "я здесь"})
	_, _ = s.Append("tgg:two", Entry{AuthorID: "tg:2", Text: "я здесь"})
	groups, err := s.GroupsForAuthor("tg:1")
	if err != nil || len(groups) != 1 || groups[0] != "tgg:one" {
		t.Fatalf("groups = %#v, %v", groups, err)
	}
}

func TestPersonalExportAndRemovalNeverExposeOtherAuthors(t *testing.T) {
	s, err := Open(t.TempDir(), testKey(), 48)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.Enable("tgg:family"); err != nil {
		t.Fatal(err)
	}
	_, _ = s.Append("tgg:family", Entry{AuthorID: "tg:one", Text: "моё"})
	_, _ = s.Append("tgg:family", Entry{AuthorID: "tg:two", Text: "чужое"})
	export, err := s.EntriesForAuthor("tg:one")
	if err != nil || len(export) != 1 || len(export[0].Entries) != 1 || export[0].Entries[0].Text != "моё" {
		t.Fatalf("owner export = %#v, %v", export, err)
	}
	if n, err := s.RemoveAuthor("tg:one"); err != nil || n != 1 {
		t.Fatalf("remove = %d, %v", n, err)
	}
	entries, _, err := s.Messages("tgg:family", time.Time{})
	if err != nil || len(entries) != 1 || entries[0].AuthorID != "tg:two" || entries[0].Text != "чужое" {
		t.Fatalf("other author after erase = %#v, %v", entries, err)
	}
}
