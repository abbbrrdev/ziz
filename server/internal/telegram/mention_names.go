package telegram

import (
	"strings"
	"unicode/utf16"
)

// Telegram entity offsets and lengths are measured in UTF-16 code units.
func telegramMentionNames(text string, entities []tgEntity) []string {
	units := utf16.Encode([]rune(text))
	var names []string
	for _, entity := range entities {
		if entity.Type != "mention" || entity.Offset < 0 || entity.Length < 2 || entity.Offset > len(units) || entity.Length > len(units)-entity.Offset {
			continue
		}
		name := string(utf16.Decode(units[entity.Offset : entity.Offset+entity.Length]))
		if strings.HasPrefix(name, "@") {
			names = append(names, name[1:])
		}
	}
	return names
}
