package app

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/rauan/ziz/internal/config"
	"github.com/rauan/ziz/internal/onboarding"
	"github.com/rauan/ziz/internal/store"
)

// newMobileResolveTestApp builds the minimum *app resolveMobileHandle needs
// — no router, no agent — since none of these tests sends an actual code.
func newMobileResolveTestApp(t *testing.T) *app {
	t.Helper()
	ob, err := onboarding.Open(t.TempDir(), make([]byte, 32))
	if err != nil {
		t.Fatal(err)
	}
	st, err := store.Open(t.TempDir(), testKey)
	if err != nil {
		t.Fatal(err)
	}
	cfg := &config.Config{
		Mobile: true, SecretKey: make([]byte, 32), PublicURL: "https://ziz.example.kz", DataDir: t.TempDir(),
		Operators: map[string]string{}, AllowedHandles: map[string]bool{},
	}
	a := &app{cfg: cfg, log: slog.New(slog.NewTextHandler(io.Discard, nil)), onboarding: ob, store: st}
	if err := a.openMobileStores(cfg); err != nil {
		t.Fatal(err)
	}
	return a
}

func TestResolveMobileHandleFromOperators(t *testing.T) {
	a := newMobileResolveTestApp(t)
	a.cfg.Operators["tg:555"] = "Админ"

	handle, channel, found := a.resolveMobileHandle(context.Background(), "tg:555")
	if !found || handle != "tg:555" || channel != "telegram" {
		t.Fatalf("handle=%q channel=%q found=%v", handle, channel, found)
	}
}

func TestResolveMobileHandleFromAllowedHandles(t *testing.T) {
	a := newMobileResolveTestApp(t)
	a.cfg.AllowedHandles[config.NormalizeHandle("+77011234567")] = true

	// Entered in a messy local format — must still normalize and match.
	handle, channel, found := a.resolveMobileHandle(context.Background(), "8 (701) 123-45-67")
	if !found || handle != "+77011234567" || channel != "imessage" {
		t.Fatalf("handle=%q channel=%q found=%v", handle, channel, found)
	}
}

func TestResolveMobileHandleFromTelegramUsernameTable(t *testing.T) {
	a := newMobileResolveTestApp(t)
	if err := a.mobile.usernames.Set("xxzbr", "tg:627500744"); err != nil {
		t.Fatal(err)
	}
	if _, err := a.onboarding.Legacy("tg:627500744", "v1", time.Now()); err != nil {
		t.Fatal(err)
	}

	// What the mobile app actually sends after its own normalization ("xxzbr" → "@xxzbr").
	handle, channel, found := a.resolveMobileHandle(context.Background(), "@xxzbr")
	if !found || handle != "tg:627500744" || channel != "telegram" {
		t.Fatalf("handle=%q channel=%q found=%v", handle, channel, found)
	}

	// A stale username (person renamed) must stop resolving once Set moves on.
	if err := a.mobile.usernames.Set("newname", "tg:627500744"); err != nil {
		t.Fatal(err)
	}
	if _, _, found := a.resolveMobileHandle(context.Background(), "@xxzbr"); found {
		t.Fatal("old username still resolves after the person renamed")
	}
	if handle, channel, found := a.resolveMobileHandle(context.Background(), "@newname"); !found || handle != "tg:627500744" || channel != "telegram" {
		t.Fatalf("new username: handle=%q channel=%q found=%v", handle, channel, found)
	}
}

func TestResolveMobileHandlePhonePicksMostRecentChannel(t *testing.T) {
	a := newMobileResolveTestApp(t)
	const imsg = "+77011234567"
	const wa = "wa:77011234567@s.whatsapp.net"
	older := time.Now().Add(-48 * time.Hour)
	newer := time.Now()

	if err := a.store.AppendHistory(imsg, store.Turn{Role: "user", Text: "hi", At: older}); err != nil {
		t.Fatal(err)
	}
	if err := a.store.AppendHistory(wa, store.Turn{Role: "user", Text: "hi", At: newer}); err != nil {
		t.Fatal(err)
	}
	handle, channel, found := a.resolveMobileHandle(context.Background(), "87011234567")
	if !found || handle != wa || channel != "whatsapp" {
		t.Fatalf("expected the more recent WhatsApp dialogue to win: handle=%q channel=%q found=%v", handle, channel, found)
	}

	// Flip which channel talked more recently — the winner must flip too.
	if err := a.store.AppendHistory(imsg, store.Turn{Role: "user", Text: "hi again", At: time.Now().Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	handle, channel, found = a.resolveMobileHandle(context.Background(), "87011234567")
	if !found || handle != imsg || channel != "imessage" {
		t.Fatalf("expected iMessage to win after a more recent message: handle=%q channel=%q found=%v", handle, channel, found)
	}
}

func TestResolveMobileHandleUnknown(t *testing.T) {
	a := newMobileResolveTestApp(t)
	handle, channel, found := a.resolveMobileHandle(context.Background(), "+77000000000")
	if found || handle != "" || channel != "" {
		t.Fatalf("handle=%q channel=%q found=%v", handle, channel, found)
	}
}
