// Package lint holds repo-wide static checks that don't belong to any one
// package (file size, in this case). See CLAUDE.md "Новая функциональность —
// отдельный файл": app.go grew to 2266 lines before it was split into 13
// files in docs/tasks/15-split-app.md-style refactor; this test keeps that
// from happening again.
package lint

import (
	"bufio"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// maxLines is the limit for any single non-test, non-generated .go file.
const maxLines = 500

// legacyOversized predates this test and is not part of any task that's
// touching it — shrink it opportunistically, but don't grow it further, and
// never add a new entry here: split a new file instead (see CLAUDE.md).
var legacyOversized = map[string]bool{
	"internal/browser/session.go":   true,
	"internal/telegram/telegram.go": true,
	"internal/agent/agent.go":       true,
	"internal/voice/call.go":        true,
	"internal/config/config.go":     true,
	"internal/desktop/desktop.go":   true,
	"internal/connector/oauth.go":   true,
	"internal/voice/dialer.go":      true,
}

// skipDirs are non-Go-source trees under the module root.
var skipDirs = map[string]bool{
	"bin":    true,
	"data":   true,
	"deploy": true,
	".git":   true,
}

func TestNoNonTestFileOverLineLimit(t *testing.T) {
	root := moduleRoot(t)
	var violations []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if skipDirs[d.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if legacyOversized[rel] {
			return nil
		}
		generated, n, err := inspect(path)
		if err != nil {
			return err
		}
		if generated || n <= maxLines {
			return nil
		}
		violations = append(violations, rel+": "+strconv.Itoa(n)+" lines")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(violations) == 0 {
		return
	}
	sort.Strings(violations)
	t.Fatalf("non-test .go files over the %d-line limit — split into separate files instead (see CLAUDE.md \"Новая функциональность — отдельный файл\"):\n%s",
		maxLines, strings.Join(violations, "\n"))
}

// inspect reports whether the file carries Go's standard "generated code"
// marker (anywhere in the first few lines, per the convention
// golang.org/s/generatedcode describes) and its total line count.
func inspect(path string) (generated bool, lines int, err error) {
	f, err := os.Open(path)
	if err != nil {
		return false, 0, err
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)
	checked := 0
	for scanner.Scan() {
		lines++
		if checked < 5 {
			checked++
			if strings.Contains(scanner.Text(), "Code generated") && strings.Contains(scanner.Text(), "DO NOT EDIT") {
				generated = true
			}
		}
	}
	return generated, lines, scanner.Err()
}

// moduleRoot resolves to <repo>/server regardless of the working directory
// the test runner uses, via this file's own location.
func moduleRoot(t *testing.T) string {
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("runtime.Caller failed")
	}
	// this file lives at server/internal/lint/lint_test.go
	return filepath.Join(filepath.Dir(file), "..", "..")
}
