package sites

import "testing"

func TestLangFromDefaultsToRuWithoutAttachedLang(t *testing.T) {
	if got := LangFrom(t.Context()); got != "ru" {
		t.Fatalf("LangFrom with no attached lang = %q, want ru", got)
	}
}
