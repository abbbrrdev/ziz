package i18n

import "testing"

func TestKeyParityAcrossLocales(t *testing.T) {
	keys := map[string]map[string]bool{} // key -> set of langs that have it
	for lang, m := range catalog {
		for key := range m {
			if keys[key] == nil {
				keys[key] = map[string]bool{}
			}
			keys[key][lang] = true
		}
	}
	for key, langs := range keys {
		for _, want := range Langs {
			if !langs[want] {
				t.Errorf("key %q is missing from locale %q", key, want)
			}
		}
	}
}

func TestPluralFormRu(t *testing.T) {
	cases := map[int]string{
		1: "one", 21: "one", 31: "one",
		2: "few", 3: "few", 4: "few", 22: "few", 23: "few",
		5: "many", 0: "many", 6: "many", 11: "many", 12: "many", 13: "many", 14: "many", 15: "many", 25: "many",
	}
	for n, want := range cases {
		if got := ruPluralForm(n); got != want {
			t.Errorf("ruPluralForm(%d) = %q, want %q", n, got, want)
		}
	}
}

func TestPluralFormKkAlwaysOther(t *testing.T) {
	for _, n := range []int{0, 1, 2, 5, 11, 21, 22} {
		if got := pluralForm("kk", n); got != "other" {
			t.Errorf("pluralForm(kk, %d) = %q, want %q", n, got, "other")
		}
	}
}

func TestPluralFormEn(t *testing.T) {
	if got := pluralForm("en", 1); got != "one" {
		t.Errorf("pluralForm(en, 1) = %q, want one", got)
	}
	for _, n := range []int{0, 2, 5, 11, 21} {
		if got := pluralForm("en", n); got != "other" {
			t.Errorf("pluralForm(en, %d) = %q, want other", n, got)
		}
	}
}

func TestTNRussianDayWord(t *testing.T) {
	cases := map[int]string{1: "день", 2: "дня", 5: "дней", 11: "дней", 21: "день", 22: "дня"}
	for n, want := range cases {
		if got := TN("ru", "helpers.day_word", n); got != want {
			t.Errorf("TN(ru, day_word, %d) = %q, want %q", n, got, want)
		}
	}
}

func TestTNKazakhSingleForm(t *testing.T) {
	for _, n := range []int{1, 2, 5, 11, 21, 22} {
		if got := TN("kk", "helpers.day_word", n); got != "күн" {
			t.Errorf("TN(kk, day_word, %d) = %q, want күн", n, got)
		}
	}
}

func TestTNEnglishDayWord(t *testing.T) {
	if got := TN("en", "helpers.day_word", 1); got != "day" {
		t.Errorf("TN(en, day_word, 1) = %q, want day", got)
	}
	if got := TN("en", "helpers.day_word", 5); got != "days" {
		t.Errorf("TN(en, day_word, 5) = %q, want days", got)
	}
}

func TestRenderDefaultsEmptyToRu(t *testing.T) {
	if got := Render(""); got != "ru" {
		t.Errorf("Render(\"\") = %q, want ru", got)
	}
}

func TestRenderUnknownFallsBackToEn(t *testing.T) {
	for _, lang := range []string{"tr", "zh", "fr", "xx"} {
		if got := Render(lang); got != "en" {
			t.Errorf("Render(%q) = %q, want en", lang, got)
		}
	}
}

func TestTUnknownLanguageRendersInEnglish(t *testing.T) {
	if got := T("tr", "helpers.footer"); got != T("en", "helpers.footer") {
		t.Errorf("T(tr, ...) = %q, want English fallback %q", got, T("en", "helpers.footer"))
	}
}

// TestResolveFallbackChain exercises resolve()'s lang -> en -> ru chain
// directly against the real catalog, by temporarily removing a key from
// one locale rather than inventing a throwaway key that would otherwise
// have to ship in the production JSON files just for this test.
func TestResolveFallbackChain(t *testing.T) {
	const key = "helpers.footer"
	saved := catalog["kk"][key]
	delete(catalog["kk"], key)
	defer func() { catalog["kk"][key] = saved }()

	if got := T("kk", key); got != T("en", key) {
		t.Errorf("T(kk, %s) with kk entry removed = %q, want en fallback %q", key, got, T("en", key))
	}

	savedEn := catalog["en"][key]
	delete(catalog["en"], key)
	defer func() { catalog["en"][key] = savedEn }()

	if got := T("kk", key); got != T("ru", key) {
		t.Errorf("T(kk, %s) with kk+en entries removed = %q, want ru fallback %q", key, got, T("ru", key))
	}
}

func TestTMissingKeyEverywhereReturnsBracketedKey(t *testing.T) {
	if got := T("ru", "no.such.key"); got != "[no.such.key]" {
		t.Errorf("T(ru, no.such.key) = %q, want [no.such.key]", got)
	}
}

func TestDetectLang(t *testing.T) {
	cases := map[string]string{
		"Привет, как дела?":   "ru",
		"Сәлем, қалайсың?":     "kk",
		"Hello, how are you?": "en",
		"":                    "en",
	}
	for text, want := range cases {
		if got := DetectLang(text); got != want {
			t.Errorf("DetectLang(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestHasLetters(t *testing.T) {
	if HasLetters("👍") || HasLetters("123") || HasLetters("!!!") {
		t.Error("HasLetters should be false for emoji/digits/punctuation only")
	}
	if !HasLetters("ok") {
		t.Error("HasLetters should be true for text with letters")
	}
}

func TestFromAcceptLanguage(t *testing.T) {
	cases := map[string]string{
		"en-US,en;q=0.9,ru;q=0.8": "en",
		"kk-KZ,kk;q=0.9":          "kk",
		"ru-RU,ru;q=0.9,en;q=0.8": "ru",
		"fr-FR,fr;q=0.9":          "ru",
		"":                       "ru",
	}
	for header, want := range cases {
		if got := FromAcceptLanguage(header); got != want {
			t.Errorf("FromAcceptLanguage(%q) = %q, want %q", header, got, want)
		}
	}
}
