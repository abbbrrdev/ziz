package agent

import (
	"strings"
	"testing"
)

func TestNormalizeTitleIgnoresPunctuation(t *testing.T) {
	cases := []struct{ a, b string }{
		{"Голодные игры: Рассвет Жатвы", "Голодные игры Рассвет Жатвы"},
		{"Голодные игры, Рассвет Жатвы!", "голодные игры рассвет жатвы"},
		{"  Дюна   2  ", "дюна 2"},
	}
	for _, c := range cases {
		if got, want := normalizeTitle(c.a), normalizeTitle(c.b); got != want {
			t.Errorf("normalizeTitle(%q)=%q, normalizeTitle(%q)=%q, want equal", c.a, got, c.b, want)
		}
	}
}

func TestNormalizeTitleSubstringSurvivesMissingColon(t *testing.T) {
	name := normalizeTitle("Голодные игры: Рассвет Жатвы")
	query := normalizeTitle("Голодные игры Рассвет Жатвы")
	if !strings.Contains(name, query) {
		t.Fatalf("query %q should be a substring of normalized name %q", query, name)
	}
}
