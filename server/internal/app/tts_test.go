package app

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/elder"
	"github.com/rauan/ziz/internal/store"
)

func TestVoiceReplyCommandsPersistPreference(t *testing.T) {
	dir := t.TempDir()
	st, err := store.Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	im := &fakeIMessage{}
	a := &app{cfg: &config.Config{}, log: slog.New(slog.NewTextHandler(io.Discard, nil)), store: st}
	d := &dispatcher{ctx: context.Background(), a: a}
	a.processIncomingText(d, router{im: im}, "+77011234567", "отвечай голосом")
	if got := st.User("+77011234567", 0).VoiceReplies; got != "on" {
		t.Fatalf("mode=%q", got)
	}
	a.processIncomingText(d, router{im: im}, "+77011234567", "отвечай текстом")
	if got := st.User("+77011234567", 0).VoiceReplies; got != "off" {
		t.Fatalf("mode=%q", got)
	}
	if len(im.sent) != 2 {
		t.Fatalf("acks=%v", im.sent)
	}
	reopened, err := store.Open(dir, testKey)
	if err != nil {
		t.Fatal(err)
	}
	if got := reopened.User("+77011234567", 0).VoiceReplies; got != "off" {
		t.Fatalf("reopened mode=%q", got)
	}
}

func TestVoiceSettingsIncomingMessagePreferenceAndElder(t *testing.T) {
	st, err := store.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	a := &app{cfg: &config.Config{TTSSpeed: 1}, store: st}
	d := &dispatcher{a: a}
	if enabled, _ := d.voiceSettings("u", true); !enabled {
		t.Fatal("voice message should default to voice replies")
	}
	if enabled, _ := d.voiceSettings("u", false); enabled {
		t.Fatal("ordinary text should default to text")
	}
	if err := st.SetVoiceReplies("u", "on"); err != nil {
		t.Fatal(err)
	}
	if enabled, _ := d.voiceSettings("u", false); !enabled {
		t.Fatal("explicit voice preference was ignored")
	}
	if err := st.SetVoiceReplies("u", "off"); err != nil {
		t.Fatal(err)
	}
	if enabled, _ := d.voiceSettings("u", true); enabled {
		t.Fatal("explicit text preference was ignored")
	}

	es, err := elder.Open(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = es.Add(elder.Elder{Phone: "+77011234567", Name: "Тест", Language: "kk", Helpers: []elder.Helper{{Handle: "tg:1", Name: "Помощник"}}}); err != nil {
		t.Fatal(err)
	}
	if err = es.SetConsentArea("+77011234567", elder.AreaHelp, true, time.Now()); err != nil {
		t.Fatal(err)
	}
	a.elders = es
	if enabled, speed := d.voiceSettings("+77011234567", false); !enabled || speed >= 1 {
		t.Fatalf("elder voice settings = %v, %v", enabled, speed)
	}
}

func TestVoiceReplyTextSummarizesLongAndStructuredAnswers(t *testing.T) {
	long := "Первый короткий вывод. " + strings.Repeat("Подробное объяснение. ", 40) + "\nhttps://example.org/"
	got := voiceReplyText(long)
	if !strings.HasPrefix(got, "Коротко: Первый короткий вывод.") || strings.Contains(got, "https://") || len([]rune(got)) > 340 {
		t.Fatalf("summary=%q", got)
	}
	structured := voiceReplyText("Итог готов.\n| A | B |\n|---|---|\n| 1 | 2 |\n```go\nsecret()\n```")
	if strings.Contains(structured, "|") || strings.Contains(structured, "secret") || strings.Contains(structured, "```") {
		t.Fatalf("structured voice text=%q", structured)
	}
}
