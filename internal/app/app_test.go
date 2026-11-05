package app

import (
	"context"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/config"
)

type fakeChannel struct{ sent []string }

func (f *fakeChannel) Name() string                                          { return config.ChannelWhatsApp }
func (f *fakeChannel) Prefix() string                                        { return "wa:" }
func (f *fakeChannel) Start(context.Context, Host) error                     { return nil }
func (f *fakeChannel) Typing(context.Context, string)                        {}
func (f *fakeChannel) Check(context.Context, *config.Config) (string, error) { return "ok", nil }
func (f *fakeChannel) Send(_ context.Context, to, text string) error {
	f.sent = append(f.sent, to+"|"+text)
	return nil
}

func TestPluginsAndRouting(t *testing.T) {
	wa := &fakeChannel{}
	cfg := &config.Config{Channels: []string{config.ChannelTelegram, config.ChannelWhatsApp}}

	got, err := enabledPlugins(cfg, []Channel{wa})
	if err != nil || len(got) != 1 {
		t.Fatalf("enabled=%v err=%v", got, err)
	}
	if _, err := enabledPlugins(cfg, nil); err == nil || !strings.Contains(err.Error(), "whatsapp") {
		t.Fatalf("missing plugin must explain how to build it, got %v", err)
	}

	r := router{plugins: got}
	if err := r.Send(context.Background(), "wa:77077287356@s.whatsapp.net", "привет"); err != nil {
		t.Fatal(err)
	}
	if len(wa.sent) != 1 || wa.sent[0] != "wa:77077287356@s.whatsapp.net|привет" {
		t.Fatalf("sent %v", wa.sent)
	}
	if err := r.Send(context.Background(), "tg:1", "x"); err == nil {
		t.Fatal("telegram is disabled — must error")
	}
}
