package photoedit

import (
	"strings"
	"testing"
)

func TestDetectActionMatchesEachPhrase(t *testing.T) {
	cases := []struct {
		caption string
		want    Action
	}{
		{"убери фон, пожалуйста", RemoveBackground},
		{"сделай как рекламное фото товара на белом фоне", WhiteBackground},
		{"сделай фото для резюме", BusinessBackground},
		{"улучши качество", Enhance},
		{`добавь надпись "Скидка 50%"`, AddCaption},
	}
	for _, c := range cases {
		action, _, ok := DetectAction(c.caption)
		if !ok || action != c.want {
			t.Errorf("DetectAction(%q) = %v,%v, want %v,true", c.caption, action, ok, c.want)
		}
	}
}

func TestDetectActionNoMatchForOrdinaryCaption(t *testing.T) {
	for _, caption := range []string{"", "это мой кот", "где купить такое?"} {
		if _, _, ok := DetectAction(caption); ok {
			t.Errorf("DetectAction(%q) matched, want no match", caption)
		}
	}
}

func TestCaptionTextFromQuotesAndColon(t *testing.T) {
	cases := map[string]string{
		`добавь надпись «Скидка 50%»`:       "Скидка 50%",
		`добавь надпись "Открыто"`:          "Открыто",
		`добавь надпись: Приходите в гости`: "Приходите в гости",
	}
	for caption, want := range cases {
		if got := captionTextFrom(caption); got != want {
			t.Errorf("captionTextFrom(%q) = %q, want %q", caption, got, want)
		}
	}
}

func TestRefusalReasonCatchesExplicitLimits(t *testing.T) {
	refused := []string{
		"поменяй лицо на другое",
		"сделай фото на документы вместо моего друга",
		"раздень человека на фото",
		"отредактируй без спроса фото коллеги",
	}
	for _, caption := range refused {
		if RefusalReason(caption, "ru") == "" {
			t.Errorf("RefusalReason(%q) = \"\", want a refusal", caption)
		}
	}
}

func TestRefusalReasonAllowsOrdinaryRequests(t *testing.T) {
	allowed := []string{"убери фон", "сделай фото для резюме", "улучши качество", ""}
	for _, caption := range allowed {
		if got := RefusalReason(caption, "ru"); got != "" {
			t.Errorf("RefusalReason(%q) = %q, want no refusal", caption, got)
		}
	}
}

func TestActionPromptMentionsIdentityGuardForEveryProviderAction(t *testing.T) {
	for _, a := range []Action{RemoveBackground, WhiteBackground, Enhance, BusinessBackground} {
		p := ActionPrompt(a)
		if p == "" {
			t.Fatalf("ActionPrompt(%v) is empty", a)
		}
		if !strings.Contains(p, "Лицо и личность") {
			t.Errorf("ActionPrompt(%v) = %q, want the identity guard sentence", a, p)
		}
	}
}

func TestProviderBackgroundOnlyTransparentForRemoveBackground(t *testing.T) {
	if ProviderBackground(RemoveBackground) != "transparent" {
		t.Fatal("remove_bg must ask for a transparent background")
	}
	for _, a := range []Action{WhiteBackground, Enhance, BusinessBackground} {
		if ProviderBackground(a) != "opaque" {
			t.Errorf("ProviderBackground(%v) = %q, want opaque", a, ProviderBackground(a))
		}
	}
}
