package main

import "strings"

// A small, independent re-implementation of script detection so this tool
// doesn't need to import internal/sites or internal/agent.

// detectLang picks the reply's dominant script, so a Russian translation
// that quotes the original (e.g. "お茶 — чай") still counts as Russian. One
// hanzi carries roughly a word, so it is weighted like three letters.
func detectLang(s string) string {
	s = strings.ToLower(s)
	var cjk, cyr, lat int
	kazakh := false
	for _, r := range s {
		switch {
		case r >= 0x4E00 && r <= 0x9FFF:
			cjk += 3
		case strings.ContainsRune("әғқңөұүһі", r):
			cyr++
			kazakh = true
		case (r >= 'а' && r <= 'я') || r == 'ё':
			cyr++
		case r >= 'a' && r <= 'z':
			lat++
		}
	}
	switch {
	case cjk > 0 && cjk >= cyr && cjk >= lat:
		return "zh"
	case cyr > 0 && cyr >= lat && kazakh:
		return "kk"
	case cyr > 0 && cyr >= lat:
		return "ru"
	}
	return "en"
}
