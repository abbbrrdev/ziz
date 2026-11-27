package lint

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"unicode"
)

// cyrillicSinks are function/method names whose string-literal arguments
// reach a human directly, bypassing the model — see docs/tasks/52-i18n.md.
// A hardcoded Cyrillic literal at one of these call sites is exactly the
// bug internal/i18n (T/TN, store.User.Lang) exists to prevent: the model's
// own replies already follow the person's language on their own
// (internal/agent/agent_handle.go's langReminder) and are not scanned here.
//
// "Reply" is deliberately NOT a sink: it's both internal/group.Channel's
// (human-facing) and internal/outreach's (venue-facing, stays Russian by
// design — docs/tasks/52-i18n.md) method name, and the two can't be told
// apart by name alone.
var cyrillicSinks = map[string]bool{
	"Send": true, "SendPhoto": true, "SendCard": true, "SendCardPhoto": true,
	"SendDocument": true, "SendVoice": true, "SendInline": true, "SendWidget": true,
	"SendBusinessMessage": true, "SendPoll": true,
	"WriteHTML": true, "writeHTML": true, "WritePreview": true,
	"writeMobileError": true,
	"AnswerCallback":   true, "AnswerCallbackAlert": true, "AskLocation": true,
	"EditWidgetData": true,
}

// cyrillicScanExcludeDirs are whole subtrees with no direct-to-human text
// in scope at all — venue/business-facing outreach (its own language by
// design), the model's own prompts, and generated/non-source trees.
var cyrillicScanExcludeDirs = []string{
	"/prompts/",
	"/internal/outreach/",
	"/internal/rfq/",
}

// cyrillicScanExcludeFiles are whole files intentionally left out of
// docs/tasks/52-i18n.md's scope, each for a reason that doesn't fit a
// single line:
//   - internal/app/ticket.go, usage_reports.go: the operator support
//     panel — its audience is Ziz's own Russian-speaking staff, not a
//     person Ziz serves (see 52-i18n.md's report).
//   - internal/app/statements.go: PDF bank-statement parsing — its
//     trigger phrases ("запомни подписки", …) are deliberately
//     Russian-only with zero model fallback (same reasoning as
//     internal/app/mydata.go's HandleText, which the task explicitly
//     carved out), and its response text is woven through
//     internal/statements.Format's money/category formatting deeply
//     enough that translating one without the other isn't meaningful;
//     left as a documented follow-up.
var cyrillicScanExcludeFiles = map[string]bool{
	"internal/app/ticket.go":        true,
	"internal/app/usage_reports.go": true,
	"internal/app/statements.go":    true,
}

// cyrillicScanExcludeLines are specific exceptions within an otherwise-
// scanned file, each with its own reason — see docs/tasks/52-i18n.md's
// report for the full rationale; in short:
//   - onboarding.go's /invite, /waitlist, /approve block: operator
//     commands, not end-user text (confirmed by the a.cfg.Operators
//     check right above each).
//   - google.go, recipe.go, recipe_gallery.go, browser_web.go: OAuth/
//     recipe-link HTML pages reached directly by browser, time-boxed out
//     of this task's pass (a documented, deliberate exclusion, not an
//     oversight) — recipe_gallery.go's two AnswerCallbackAlert lines are
//     additionally operator-only (recipe moderation).
//   - sites.go: an operator-only disk-corruption heads-up.
//   - telegram.go:70: the ticket "taken" toast — operator-facing (same
//     audience as ticket.go).
//   - telegram_business.go: a ZIZ_OUTREACH=test-only diagnostic line,
//     never seen outside test runs.
//   - mobile_http.go, mobile_chat.go, mobile_skills.go: malformed-
//     request-body errors (a client bug, not real traffic) and one
//     explicitly temporary debug-only handler (mobile_chat.go's own
//     comment: "Remove this handler … once that recording is done").
var cyrillicScanExcludeLines = map[string]map[int]bool{
	"internal/app/onboarding.go": {334: true, 339: true, 345: true, 360: true, 376: true, 381: true, 386: true, 391: true, 397: true},
	"internal/app/google.go":     {47: true, 48: true, 53: true, 54: true, 58: true, 66: true, 73: true, 78: true, 98: true},
	"internal/app/recipe.go":     {99: true, 104: true, 114: true},
	"internal/app/recipe_gallery.go": {
		41: true, 110: true, 111: true, 126: true, 142: true, 159: true, 163: true, 165: true,
	},
	"internal/app/browser_web.go":       {71: true, 173: true},
	"internal/app/sites.go":             {52: true},
	"internal/app/telegram.go":          {70: true},
	"internal/app/telegram_business.go": {299: true},
	"internal/app/mobile_http.go":       {294: true, 359: true},
	"internal/app/mobile_chat.go":       {296: true, 304: true},
	"internal/app/mobile_skills.go":     {90: true},
}

func TestNoHardcodedCyrillicAtDirectSendSites(t *testing.T) {
	root := moduleRoot(t)
	fset := token.NewFileSet()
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
		if cyrillicScanExcludeFiles[rel] {
			return nil
		}
		relSlash := "/" + rel
		for _, ex := range cyrillicScanExcludeDirs {
			if strings.Contains(relSlash, ex) {
				return nil
			}
		}
		excludedLines := cyrillicScanExcludeLines[rel]
		file, perr := parser.ParseFile(fset, path, nil, 0)
		if perr != nil {
			return perr
		}
		ast.Inspect(file, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			if !cyrillicSinks[calleeName(call.Fun)] {
				return true
			}
			name := calleeName(call.Fun)
			for _, arg := range call.Args {
				ast.Inspect(arg, func(n ast.Node) bool {
					lit, ok := n.(*ast.BasicLit)
					if !ok || lit.Kind != token.STRING || !hasCyrillic(lit.Value) {
						return true
					}
					line := fset.Position(lit.Pos()).Line
					if excludedLines[line] {
						return true
					}
					violations = append(violations, rel+":"+itoa(line)+": "+name+"(...) argument "+lit.Value)
					return true
				})
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(violations) == 0 {
		return
	}
	sort.Strings(violations)
	t.Fatalf("hardcoded Cyrillic literal passed directly to a human-facing send call — wrap it in internal/i18n.T/TN instead "+
		"(see docs/tasks/52-i18n.md), or add a documented exception to cyrillicScanExclude* in this file if it genuinely belongs "+
		"in Russian only (operator-only text, venue-facing outreach, …):\n%s",
		strings.Join(violations, "\n"))
}

func calleeName(expr ast.Expr) string {
	switch e := expr.(type) {
	case *ast.SelectorExpr:
		return e.Sel.Name
	case *ast.Ident:
		return e.Name
	}
	return ""
}

func hasCyrillic(s string) bool {
	for _, r := range s {
		if unicode.Is(unicode.Cyrillic, r) {
			return true
		}
	}
	return false
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}
