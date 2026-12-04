package main

import (
	"strings"
	"unicode"
)

// A small, independent re-implementation of script detection so this tool
// doesn't need to import internal/sites or internal/agent.

// detectLang picks the reply's dominant script, so a Russian translation
// that quotes the original (e.g. "お茶 — чай") still counts as Russian. One
// hanzi carries roughly a word, so it is weighted like three letters.
// Kazakh letters only count outside «…» and outside capitalized words:
// a venue name like Тәп-Тәтті doesn't make a Russian reply Kazakh.
func detectLang(s string) string {
	var cjk, cyr, lat int
	kazakh, quoted, name, inWord := false, 0, false, false
	for _, orig := range s {
		r := unicode.ToLower(orig)
		if letter := unicode.IsLetter(orig); letter != inWord {
			inWord = letter
			name = letter && unicode.IsUpper(orig) // a capitalized word: a name like Тәп-Тәтті
		}
		switch {
		case r == '«':
			quoted++
		case r == '»' && quoted > 0:
			quoted--
		case r >= 0x4E00 && r <= 0x9FFF:
			cjk += 3
		case strings.ContainsRune("әғқңөұүһі", r):
			cyr++
			// A Kazakh name in «» (a venue like «Тәп-Тәтті») doesn't make a
			// Russian reply Kazakh.
			kazakh = kazakh || (quoted == 0 && !name)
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
