package app

import (
	"errors"
	"strings"

	"github.com/rauan/ziz/internal/group"
)

// collectionMarkReply is the group answer to a self-reported «скинул».
func collectionMarkReply(c group.Collection, author group.Author, err error) string {
	switch {
	case errors.Is(err, group.ErrCollectionRecipient):
		return "Ты получатель, тебе скидывают 🙂"
	case errors.Is(err, group.ErrAlreadyMarked):
		name := group.DisplayName(author)
		for _, p := range c.Participants {
			if p.AuthorID == author.ID {
				name = p.DisplayName()
				break
			}
		}
		return name + " уже отмечен"
	case err != nil:
		return "Не удалось найти тебя в списке сбора. Попроси получателя отметить тебя."
	}
	return "✅ Отметил: " + group.DisplayName(author)
}

// selfRecipientPhrases mean "send the money to me" — the author of the
// create request is the recipient.
var selfRecipientPhrases = []string{
	"переводить мне", "переводите мне", "переведите мне", "мне переводите", "мне переводить",
	"скидывать мне", "скидывайте мне", "скиньте мне", "мне скидывайте", "мне скидывать",
	"кидайте мне", "кидать мне", "отправляйте мне", "на мой каспи", "на мою карту", "на мой номер",
	"маған аударыңыз", "маған жіберіңіз", "send it to me", "send to me", "pay me",
}

// collectionSelfRecipient reports whether a create request names its own
// author as the recipient, by phrase or by the model passing «я»/«мне».
func collectionSelfRecipient(request, recipientName string) bool {
	switch strings.ToLower(strings.TrimSpace(recipientName)) {
	case "я", "мне", "меня", "me", "i", "self", "мен", "маған":
		return true
	case "":
	default:
		return false // the model named someone else explicitly
	}
	request = strings.ReplaceAll(request, "ё", "е")
	for _, p := range selfRecipientPhrases {
		if strings.Contains(request, p) {
			return true
		}
	}
	return false
}
