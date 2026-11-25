package app

import (
	"context"
	"testing"
)

// TestSplitPreviewMessagesSeparatesBareLinkFromSurroundingText is the
// regression test for the iMessage bug: a connect/start link only builds a
// link-preview card when the whole message is that URL — bundled with any
// other text (or a second URL, like the .ics subscription link) on the same
// message, both iMessage and WhatsApp show a bare link instead.
func TestSplitPreviewMessagesSeparatesBareLinkFromSurroundingText(t *testing.T) {
	r := router{publicURL: "https://ziz.example"}
	text := "Вот ссылка для почты:\nhttps://ziz.example/oauth/google/start/abc123\n\n" +
		"А вот подписка на встроенный календарь:\nhttps://ziz.example/cal/xyz.ics"

	got := splitPreviewMessages(text, r.previewLinkPattern())
	want := []string{
		"Вот ссылка для почты:",
		"https://ziz.example/oauth/google/start/abc123",
		"А вот подписка на встроенный календарь:\nhttps://ziz.example/cal/xyz.ics",
	}
	if len(got) != len(want) {
		t.Fatalf("got %d parts, want %d: %q", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("part %d = %q, want %q", i, got[i], want[i])
		}
	}
}

// TestSplitPreviewMessagesMatchesSiteLinks checks the other preview-worthy
// shape, a mini-site /i/<slug> link (internal/sites), and that a message
// with no preview link at all is left exactly as one piece.
func TestSplitPreviewMessagesMatchesSiteLinks(t *testing.T) {
	r := router{publicURL: "https://ziz.example"}
	text := "Вот мини-сайт:\nhttps://ziz.example/i/abcdef1234\nОткрывай, когда удобно."
	got := splitPreviewMessages(text, r.previewLinkPattern())
	want := []string{"Вот мини-сайт:", "https://ziz.example/i/abcdef1234", "Открывай, когда удобно."}
	if len(got) != len(want) {
		t.Fatalf("got %d parts, want %d: %q", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("part %d = %q, want %q", i, got[i], want[i])
		}
	}

	noLink := "Просто текст без ссылок с превью."
	if got := splitPreviewMessages(noLink, r.previewLinkPattern()); len(got) != 1 || got[0] != noLink {
		t.Fatalf("text without a preview link must stay a single message: %q", got)
	}
}

// TestSplitPreviewMessagesMatchesHelperLinks checks the mini-helper progress
// /h/<slug> link (internal/helpers) gets the same treatment as /i/<slug>.
func TestSplitPreviewMessagesMatchesHelperLinks(t *testing.T) {
	r := router{publicURL: "https://ziz.example"}
	text := "Готово! Вот твоя страница прогресса:\nhttps://ziz.example/h/abcdef1234"
	got := splitPreviewMessages(text, r.previewLinkPattern())
	want := []string{"Готово! Вот твоя страница прогресса:", "https://ziz.example/h/abcdef1234"}
	if len(got) != len(want) {
		t.Fatalf("got %d parts, want %d: %q", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("part %d = %q, want %q", i, got[i], want[i])
		}
	}
}

// TestSplitPreviewMessagesMatchesLiveViewLinks checks the one-time browser
// live-view /s/<token> link (internal/web.OneTimeLink) — used by web_task's
// CAPTCHA/SMS handoff and kino booking's login link — gets the same
// treatment, despite its token looking different (two base64url parts
// joined by a dot, not a single slug).
func TestSplitPreviewMessagesMatchesLiveViewLinks(t *testing.T) {
	r := router{publicURL: "https://ziz.example"}
	text := "Войди по одноразовой ссылке:\nhttps://ziz.example/s/eyJpIjoiYWJjIn0.dGVzdC1zaWc\nНапиши, когда войдёшь."
	got := splitPreviewMessages(text, r.previewLinkPattern())
	want := []string{"Войди по одноразовой ссылке:", "https://ziz.example/s/eyJpIjoiYWJjIn0.dGVzdC1zaWc", "Напиши, когда войдёшь."}
	if len(got) != len(want) {
		t.Fatalf("got %d parts, want %d: %q", len(got), len(want), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("part %d = %q, want %q", i, got[i], want[i])
		}
	}
}

// TestSplitPreviewMessagesIgnoresLinkMixedWithText checks the "только из
// URL" rule: a line that pairs the link with any other text on the same
// line is not split out — it already won't get a preview card either way,
// and splitting it would just produce a message that is only the link
// anyway (changing what the person sees for no reason).
func TestSplitPreviewMessagesIgnoresLinkMixedWithText(t *testing.T) {
	r := router{publicURL: "https://ziz.example"}
	text := "Ссылка: https://ziz.example/oauth/google/start/abc123 — открой её."
	if got := splitPreviewMessages(text, r.previewLinkPattern()); len(got) != 1 || got[0] != text {
		t.Fatalf("a link sharing its line with text must not be split out: %q", got)
	}
}

// TestSplitPreviewMessagesDisabledWithoutPublicURL: previewLinkPattern must
// never match anything when publicURL isn't configured (there is no host
// to anchor the match to), so Send degrades to a single message rather than
// panicking or matching an unrelated bare path.
func TestSplitPreviewMessagesDisabledWithoutPublicURL(t *testing.T) {
	r := router{}
	text := "/oauth/google/start/abc123"
	if got := splitPreviewMessages(text, r.previewLinkPattern()); len(got) != 1 || got[0] != text {
		t.Fatalf("no publicURL must mean no splitting: %q", got)
	}
}

// TestSendToIMessageSplitsPreviewLinkIntoSeparateMessages is the end-to-end
// check through router.Send for the default (iMessage) channel.
func TestSendToIMessageSplitsPreviewLinkIntoSeparateMessages(t *testing.T) {
	im := &fakeIMessage{}
	r := router{publicURL: "https://ziz.example", im: im}
	text := "Вот ссылка для почты:\nhttps://ziz.example/oauth/google/start/abc123"

	if err := r.Send(context.Background(), "+77011234567", text); err != nil {
		t.Fatal(err)
	}
	want := []string{"Вот ссылка для почты:", "https://ziz.example/oauth/google/start/abc123"}
	if len(im.sent) != len(want) {
		t.Fatalf("sent = %v, want %v", im.sent, want)
	}
	for i := range want {
		if im.sent[i] != want[i] {
			t.Fatalf("sent[%d] = %q, want %q", i, im.sent[i], want[i])
		}
	}
}

func TestSendToIMessageSeparatesDocumentPreviewLink(t *testing.T) {
	im := &fakeIMessage{}
	r := router{publicURL: "https://ziz.example", im: im}
	text := "Готово: таблица трат за ноябрь.\nhttps://ziz.example/d/Abcdefghijklmno_123456"

	if err := r.Send(context.Background(), "+77011234567", text); err != nil {
		t.Fatal(err)
	}
	want := []string{"Готово: таблица трат за ноябрь.", "https://ziz.example/d/Abcdefghijklmno_123456"}
	if len(im.sent) != len(want) {
		t.Fatalf("sent = %v, want %v", im.sent, want)
	}
	for i := range want {
		if im.sent[i] != want[i] {
			t.Fatalf("sent[%d] = %q, want %q", i, im.sent[i], want[i])
		}
	}
}

// TestSendToWhatsAppPluginSplitsPreviewLinkIntoSeparateMessages checks the
// same behaviour through a plugin channel (WhatsApp) — the task's "и
// WhatsApp, если там то же поведение" half.
func TestSendToWhatsAppPluginSplitsPreviewLinkIntoSeparateMessages(t *testing.T) {
	wa := &fakeChannel{}
	r := router{publicURL: "https://ziz.example", plugins: []Channel{wa}}
	text := "Вот ссылка:\nhttps://ziz.example/oauth/github/start/xyz789\nПодключится само."

	if err := r.Send(context.Background(), "wa:1", text); err != nil {
		t.Fatal(err)
	}
	want := []string{
		"wa:1|Вот ссылка:",
		"wa:1|https://ziz.example/oauth/github/start/xyz789",
		"wa:1|Подключится само.",
	}
	if len(wa.sent) != len(want) {
		t.Fatalf("sent = %v, want %v", wa.sent, want)
	}
	for i := range want {
		if wa.sent[i] != want[i] {
			t.Fatalf("sent[%d] = %q, want %q", i, wa.sent[i], want[i])
		}
	}
}
