package sites

import "testing"

func TestDetectLang(t *testing.T) {
	cases := map[string]string{
		"20 декабря, 19:00, ресторан Line Brew": "ru",
		"Сәлем, той жасап бер":                  "kk",
		"Create please my web site!":            "en",
		"":                                      "en",
	}
	for text, want := range cases {
		if got := DetectLang(text); got != want {
			t.Errorf("DetectLang(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestInviteLinkMetaTranslatesByLang(t *testing.T) {
	if title, kicker := InviteLinkMeta("en"); title != "Open invitation" || kicker != "INVITATION" {
		t.Fatalf("en = %q/%q", title, kicker)
	}
	if title, kicker := InviteLinkMeta("ru"); title != "Открыть приглашение" || kicker != "ПРИГЛАШЕНИЕ" {
		t.Fatalf("ru = %q/%q", title, kicker)
	}
	if title, _ := InviteLinkMeta("unknown"); title != "Открыть приглашение" {
		t.Fatalf("unknown lang should fall back to ru, got %q", title)
	}
}

func TestLangFromDefaultsToRuWithoutAttachedLang(t *testing.T) {
	if got := LangFrom(t.Context()); got != "ru" {
		t.Fatalf("LangFrom with no attached lang = %q, want ru", got)
	}
}
