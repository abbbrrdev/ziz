package app

import (
	"strings"

	"github.com/rauan/ziz/internal/group"
)

type telegramUsernameEntry struct {
	author   group.Author
	username string
}
type telegramUsernameIndex map[string]map[string]telegramUsernameEntry

func newTelegramUsernameIndex() telegramUsernameIndex { return make(telegramUsernameIndex) }
func (index telegramUsernameIndex) observe(groupID string, author group.Author, username string) {
	if author.ID == "" {
		return
	}
	if index[groupID] == nil {
		index[groupID] = make(map[string]telegramUsernameEntry)
	}
	index[groupID][author.ID] = telegramUsernameEntry{author: author, username: strings.ToLower(username)}
}
func (index telegramUsernameIndex) resolve(groupID string, names []string) []group.Author {
	var result []group.Author
	for _, name := range names {
		name = strings.ToLower(name)
		if name == "" {
			continue
		}
		var found group.Author
		matches := 0
		for _, entry := range index[groupID] {
			if entry.username == name {
				found = entry.author
				matches++
			}
		}
		if matches == 1 {
			result = append(result, found)
		}
	}
	return result
}
