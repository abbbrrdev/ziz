package app

import (
	"io"
	"log/slog"
	"testing"

	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/voice"
)

func TestOutreachTestForcesCallsTestMode(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	cfg := &config.Config{CallsDirect: true, Calls: voice.ModeLive, Outreach: voice.ModeTest, SIPUser: "test", SIPPassword: "test", OpenAIKey: "test"}
	svc := newCalls(cfg, log)
	if svc == nil || svc.Mode != voice.ModeTest {
		t.Fatal("outreach test mode must redirect calls")
	}
	if err := svc.Enabled(); err == nil {
		t.Fatal("missing test destination must fail closed")
	}
	cfg.OutreachTestTo = "+77001234567"
	svc = newCalls(cfg, log)
	if err := svc.Enabled(); err != nil {
		t.Fatalf("test config: %v", err)
	}
	cfg.Calls = voice.ModeOff
	if newCalls(cfg, log) != nil {
		t.Fatal("off must stay off")
	}
}
