package platonus

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/rauan/ziz/internal/browser"
)

// snapshotMaxRunes caps what a proactive check is allowed to read from the
// dashboard — enough for a short summary line, far from the whole page.
const snapshotMaxRunes = 4000

// Snapshot reads the page sess is currently on (expected: right after a
// successful Login) and returns its visible text plus a stable hash of it.
//
// Platonus's exact markup differs between universities, and without a real
// logged-in page to look at there is no reliable way to pick out specific
// tables (grades, schedule, attendance) today — see the package doc and
// docs/architecture/platonus.md. So this reads the raw dashboard text: good
// enough to notice "something on the page changed" (hash) and to show a
// short excerpt in chat, until a real sample narrows the scrape down to
// those specific tables.
func Snapshot(ctx context.Context, sess *browser.Session) (text, hash string, err error) {
	raw, err := sess.VisibleText(ctx)
	if err != nil {
		return "", "", fmt.Errorf("platonus: read page: %w", err)
	}
	raw = strings.TrimSpace(raw)
	sum := sha256.Sum256([]byte(raw))
	return truncateRunes(raw, snapshotMaxRunes), hex.EncodeToString(sum[:]), nil
}

func truncateRunes(s string, max int) string {
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	r := []rune(s)
	return string(r[:max]) + "…"
}
