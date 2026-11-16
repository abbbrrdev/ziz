package docstore

import (
	"regexp"
	"strings"
	"time"

	"github.com/rauan/ziz/internal/docgen"
)

// forbiddenFilenameChars covers everything Windows/macOS/iOS/Android reject
// outright, so a filename that passed sanitizeTitle is safe to show and
// re-download on every channel. Cyrillic itself is kept — every channel we
// deliver through (Telegram multipart, WhatsApp's DocumentMessage FileName,
// a macOS/APFS temp path for iMessage's AppleScript "send f to …") carries
// UTF-8 filenames correctly; see docs/architecture/documents.md.
var forbiddenFilenameChars = regexp.MustCompile(`[/\\:*?"<>|\x00-\x1f]`)

var looksAlreadyDated = regexp.MustCompile(`\b(19|20)\d{2}\b`)

func extensionFor(kind docgen.Kind) string {
	switch kind {
	case docgen.Xlsx:
		return ".xlsx"
	case docgen.Docx:
		return ".docx"
	case docgen.Pptx:
		return ".pptx"
	default:
		return ""
	}
}

// buildFilename turns a model-provided title into a safe, human-readable
// file name: forbidden characters become spaces, whitespace is collapsed,
// and a creation date is appended only if the title does not already read
// as dated (задача 30: "названия файлов ... с датой").
func buildFilename(title string, kind docgen.Kind, now time.Time) string {
	clean := strings.TrimSpace(forbiddenFilenameChars.ReplaceAllString(title, " "))
	clean = strings.Join(strings.Fields(clean), " ")
	if clean == "" {
		clean = "Документ"
	}
	if len([]rune(clean)) > 120 {
		runes := []rune(clean)
		clean = strings.TrimSpace(string(runes[:120]))
	}
	if !looksAlreadyDated.MatchString(clean) {
		clean += " " + now.Format(time.DateOnly)
	}
	return clean + extensionFor(kind)
}
