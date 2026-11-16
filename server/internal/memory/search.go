package memory

import (
	"crypto/rand"
	"encoding/hex"
	"math"
	"strings"
	"unicode"
)

func newID() string {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return "memory"
	}
	return hex.EncodeToString(b)
}

func makeChunks(records []Record) []string {
	var text strings.Builder
	for _, r := range records {
		body := strings.TrimSpace(r.Text)
		if body == "" {
			continue
		}
		role := "Ziz"
		if r.Role == "user" {
			role = "Пользователь"
		}
		if text.Len() > 0 {
			text.WriteString("\n")
		}
		text.WriteString(role + ": " + body)
	}
	return splitRunes(text.String(), maxChunkRunes)
}

func splitRunes(text string, max int) []string {
	r := []rune(strings.TrimSpace(text))
	var out []string
	for len(r) > 0 {
		n := min(len(r), max)
		if n < len(r) {
			for i := n; i > max/2; i-- {
				if unicode.IsSpace(r[i-1]) {
					n = i
					break
				}
			}
		}
		out = append(out, strings.TrimSpace(string(r[:n])))
		r = r[n:]
	}
	return out
}

func tokens(s string) map[string]bool {
	words := strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
	set := make(map[string]bool, len(words))
	for _, word := range words {
		if len([]rune(word)) >= 2 {
			set[word] = true
		}
	}
	return set
}

func keywordScore(query, text string) float64 {
	q := tokens(query)
	if len(q) == 0 {
		return 0
	}
	t := tokens(text)
	matched := 0
	for word := range q {
		if t[word] {
			matched++
		}
	}
	return float64(matched) / float64(len(q))
}

func cosine(a, b []float32) float64 {
	if len(a) == 0 || len(a) != len(b) {
		return 0
	}
	var dot, aa, bb float64
	for i := range a {
		dot += float64(a[i] * b[i])
		aa += float64(a[i] * a[i])
		bb += float64(b[i] * b[i])
	}
	if aa == 0 || bb == 0 {
		return 0
	}
	return dot / math.Sqrt(aa*bb)
}
