package app

import (
	"context"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/usage"
)

func TestUsageCommandOnlyAnswersConfiguredOperator(t *testing.T) {
	now := time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)
	recorder, err := usage.Open(t.TempDir(), usage.Options{SecretKey: make([]byte, 32), Enabled: true, Location: time.UTC, Now: func() time.Time { return now }})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := recorder.RecordContext(usage.With(context.Background(), "tg:person", usage.FeatureChat), usage.Event{Provider: "parallel", Model: "web_search", Requests: 1}); err != nil {
		t.Fatal(err)
	}
	channel := &fakeChannel{}
	a := &app{cfg: &config.Config{Operators: map[string]string{"wa:operator": "Оператор"}}, usage: recorder,
		log: slog.New(slog.NewTextHandler(io.Discard, nil)), clock: func() time.Time { return now }}
	r := router{plugins: []Channel{channel}}
	if !a.handleUsageCommand(context.Background(), r, "wa:operator", "/usage") {
		t.Fatal("usage command not handled")
	}
	if len(channel.sent) != 1 || !strings.Contains(channel.sent[0], "Расходы") {
		t.Fatalf("operator summary = %v", channel.sent)
	}
	if !a.handleUsageCommand(context.Background(), r, "wa:stranger", "/usage") || len(channel.sent) != 1 {
		t.Fatalf("unauthorized command should be consumed without a reply: %v", channel.sent)
	}
}
