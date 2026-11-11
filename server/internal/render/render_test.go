package render

import (
	"strings"
	"testing"
)

func TestFormatsMarkdownForEachChannel(t *testing.T) {
	in := "# Вечер\n- **Дюна** — *сегодня* [Билеты](https://kino.kz/ru/movie/1)\n`19:30`"
	if got, want := Telegram(in), "<b>Вечер</b>\n• <b>Дюна</b> — <i>сегодня</i> <a href=\"https://kino.kz/ru/movie/1\">Билеты</a>\n<code>19:30</code>"; got != want {
		t.Fatalf("Telegram() = %q, want %q", got, want)
	}
	if got, want := WhatsApp(in), "*Вечер*\n• *Дюна* — _сегодня_ Билеты: https://kino.kz/ru/movie/1\n`19:30`"; got != want {
		t.Fatalf("WhatsApp() = %q, want %q", got, want)
	}
	if got, want := Plain(in), "Вечер\n• Дюна — сегодня Билеты: https://kino.kz/ru/movie/1\n19:30"; got != want {
		t.Fatalf("Plain() = %q, want %q", got, want)
	}
}

func TestTelegramEscapesInvalidMarkup(t *testing.T) {
	in := "<script>& **незакрыто [x](javascript:alert(1))"
	if got, want := Telegram(in), "&lt;script&gt;&amp; **незакрыто [x](javascript:alert(1))"; got != want {
		t.Fatalf("Telegram() = %q, want %q", got, want)
	}
}

func TestTelegramChunksKeepHTMLBalanced(t *testing.T) {
	in := "**" + strings.Repeat("я", 3000) + "**"
	parts := TelegramChunks(in)
	if len(parts) < 2 {
		t.Fatalf("got %d chunks, want several", len(parts))
	}
	for _, part := range parts {
		if len(part) > TelegramLimit {
			t.Fatalf("chunk is %d bytes, limit %d", len(part), TelegramLimit)
		}
		if !strings.HasPrefix(part, "<b>") || !strings.HasSuffix(part, "</b>") {
			t.Fatalf("unbalanced chunk %q", part[:min(len(part), 40)])
		}
	}
}
