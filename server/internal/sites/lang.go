package sites

import (
	"context"
	"strings"
	"unicode"
)

// DetectLang guesses which of the three languages Ziz replies in (see
// persona.go: русский, қазақша, английский) a person's own message is
// written in. Used only to translate the handful of fixed strings this
// package (and internal/app's capture/router glue) sends itself — the
// model's own replies already follow the person's language on their own;
// these don't, because nothing here is model-generated text.
func DetectLang(text string) string {
	if strings.ContainsAny(text, "әғқңөұүһ") {
		return "kk"
	}
	for _, r := range text {
		if unicode.Is(unicode.Cyrillic, r) {
			return "ru"
		}
	}
	return "en"
}

type langKey struct{}

func withLang(ctx context.Context, lang string) context.Context {
	return context.WithValue(ctx, langKey{}, lang)
}

// LangFrom reports the language detected for the request that produced ctx
// (site_create's own text), or "ru" if none was attached.
func LangFrom(ctx context.Context) string {
	if l, ok := ctx.Value(langKey{}).(string); ok && l != "" {
		return l
	}
	return "ru"
}

// progressCollecting is the "working on it" notice sent right after
// site_create starts, before the result comes back.
func progressCollecting(lang string) string {
	switch lang {
	case "kk":
		return "Сайтты жинап жатырмын…"
	case "en":
		return "Building the site…"
	default:
		return "Собираю сайт…"
	}
}

// progressTimeout is sent instead if filling the content takes too long.
func progressTimeout(lang string) string {
	switch lang {
	case "kk":
		return "45 секундта сайтты жинап үлгермедім. Қайта көріңіз — басынан бастаймын."
	case "en":
		return "Couldn't finish the site in 45 seconds. Try again — I'll start over."
	default:
		return "Не успел собрать сайт за 45 секунд. Попробуй ещё раз — начну заново."
	}
}

// QRCaption captions the QR photo message itself (not conversational text).
func QRCaption(lang string) string {
	switch lang {
	case "kk":
		return "Сайтыңыздың QR-коды"
	case "en":
		return "Your site's QR code"
	default:
		return "QR-код вашего сайта"
	}
}

// InviteLinkMeta is the invitation link card's title/kicker in lang.
func InviteLinkMeta(lang string) (title, kicker string) {
	switch lang {
	case "kk":
		return "Шақыруды ашу", "ШАҚЫРУ"
	case "en":
		return "Open invitation", "INVITATION"
	default:
		return "Открыть приглашение", "ПРИГЛАШЕНИЕ"
	}
}
