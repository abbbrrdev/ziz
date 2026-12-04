package group

import (
	"strings"
	"unicode"
)

// placeholderName is what older code stored when a channel gave no name.
const placeholderName = "участник"

// DisplayName is how Ziz names an author in a group reply: the channel name
// when known, otherwise the last four digits of the number behind the ID
// ("…7356"). The generic "участник" is used only when the ID has no digits.
func DisplayName(a Author) string {
	if name := strings.TrimSpace(a.Name); name != "" && name != placeholderName {
		return name
	}
	if tail := idTail(a.ID); tail != "" {
		return "…" + tail
	}
	return placeholderName
}

// idTail returns the last four digits of the user part of a handle such as
// "wa:77011237356@s.whatsapp.net" or "tg:123456789".
func idTail(id string) string {
	if i := strings.IndexByte(id, ':'); i >= 0 {
		id = id[i+1:]
	}
	if i := strings.IndexByte(id, '@'); i >= 0 {
		id = id[:i]
	}
	var digits []rune
	for _, r := range id {
		if unicode.IsDigit(r) {
			digits = append(digits, r)
		}
	}
	if len(digits) < 4 {
		return ""
	}
	return string(digits[len(digits)-4:])
}

// DisplayName is the display name of a stored participant, upgrading a
// legacy placeholder to the ID-based fallback.
func (p CollectionParticipant) DisplayName() string {
	return DisplayName(Author{ID: p.AuthorID, Name: p.Name})
}

func isPlaceholderName(name string) bool {
	name = strings.TrimSpace(name)
	return name == "" || name == placeholderName || strings.HasPrefix(name, "…")
}
