package mobileapi

import (
	"context"
	"errors"
	"testing"
	"time"
)

func newTestPushStore(t *testing.T) (*PushStore, *time.Time) {
	t.Helper()
	s, err := OpenPushStore(t.TempDir(), testKey())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 26, 10, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	return s, &now
}

// fakeExpo is a PushSender test double: it returns an "ok" ticket for every
// message by default, or an error ticket for any token listed in
// errorForToken (keyed by token value, not position — PushStore.TokensFor
// iterates a map, so a test must never assume call-to-call ordering is
// stable). Every batch sent is recorded in calls.
type fakeExpo struct {
	calls         [][]ExpoMessage
	errorForToken map[string]string // token -> Details.Error
	err           error
}

func (f *fakeExpo) Send(_ context.Context, messages []ExpoMessage) ([]ExpoTicket, error) {
	f.calls = append(f.calls, messages)
	if f.err != nil {
		return nil, f.err
	}
	out := make([]ExpoTicket, len(messages))
	for i, m := range messages {
		if reason, bad := f.errorForToken[m.To]; bad {
			out[i] = ExpoTicket{Status: "error", Message: reason}
			out[i].Details.Error = reason
			continue
		}
		out[i] = ExpoTicket{Status: "ok", ID: "ticket"}
	}
	return out, nil
}

func TestPushRegisterLifecycle(t *testing.T) {
	s, _ := newTestPushStore(t)
	if err := s.Register("tg:1", "ExponentPushToken[abc]", PushPlatformIOS); err != nil {
		t.Fatal(err)
	}
	targets := s.TokensFor("tg:1")
	if len(targets) != 1 || targets[0].Token != "ExponentPushToken[abc]" || targets[0].Platform != PushPlatformIOS {
		t.Fatalf("targets = %+v", targets)
	}
	// A second device for the same owner adds, doesn't replace.
	if err := s.Register("tg:1", "ExponentPushToken[def]", PushPlatformAndroid); err != nil {
		t.Fatal(err)
	}
	if len(s.TokensFor("tg:1")) != 2 {
		t.Fatalf("expected 2 devices, got %d", len(s.TokensFor("tg:1")))
	}
	// Unregister by the wrong owner does nothing.
	if ok, err := s.Unregister("tg:2", "ExponentPushToken[abc]"); err != nil || ok {
		t.Fatalf("ok=%v err=%v, want ok=false", ok, err)
	}
	if ok, err := s.Unregister("tg:1", "ExponentPushToken[abc]"); err != nil || !ok {
		t.Fatalf("ok=%v err=%v, want ok=true", ok, err)
	}
	if len(s.TokensFor("tg:1")) != 1 {
		t.Fatalf("expected 1 device left, got %d", len(s.TokensFor("tg:1")))
	}
}

func TestPushRegisterValidation(t *testing.T) {
	s, _ := newTestPushStore(t)
	if err := s.Register("tg:1", "", PushPlatformIOS); !errors.Is(err, ErrEmptyPushToken) {
		t.Fatalf("empty token: err = %v", err)
	}
	if err := s.Register("tg:1", "tok", "windows-phone"); !errors.Is(err, ErrInvalidPushPlatform) {
		t.Fatalf("bad platform: err = %v", err)
	}
}

// TestPushTokenMovesToNewestOwner: a device that signs out and back in as
// someone else must stop pushing to the old owner.
func TestPushTokenMovesToNewestOwner(t *testing.T) {
	s, _ := newTestPushStore(t)
	const token = "ExponentPushToken[shared]"
	if err := s.Register("tg:1", token, PushPlatformIOS); err != nil {
		t.Fatal(err)
	}
	if err := s.Register("tg:2", token, PushPlatformIOS); err != nil {
		t.Fatal(err)
	}
	if len(s.TokensFor("tg:1")) != 0 {
		t.Fatalf("old owner still has the token: %+v", s.TokensFor("tg:1"))
	}
	if len(s.TokensFor("tg:2")) != 1 {
		t.Fatalf("new owner missing the token: %+v", s.TokensFor("tg:2"))
	}
}

func TestNotifyOutgoingSendsToEveryDevice(t *testing.T) {
	s, _ := newTestPushStore(t)
	_ = s.Register("tg:1", "tokA", PushPlatformIOS)
	_ = s.Register("tg:1", "tokB", PushPlatformAndroid)
	expo := &fakeExpo{}
	mgr := &PushManager{Store: s, Sender: expo, PerHour: 20}

	sent, err := mgr.NotifyOutgoing(context.Background(), "tg:1", "Напоминание: встреча в 15:00", "Новое сообщение от Ziz")
	if err != nil {
		t.Fatal(err)
	}
	if sent != 2 {
		t.Fatalf("sent = %d, want 2", sent)
	}
	if len(expo.calls) != 1 || len(expo.calls[0]) != 2 {
		t.Fatalf("calls = %+v", expo.calls)
	}
	for _, m := range expo.calls[0] {
		if m.Title != "Ziz" {
			t.Fatalf("title = %q, want Ziz", m.Title)
		}
		if m.Body != "Напоминание: встреча в 15:00" {
			t.Fatalf("body = %q", m.Body)
		}
	}
}

func TestNotifyOutgoingNoDevicesIsANoop(t *testing.T) {
	s, _ := newTestPushStore(t)
	expo := &fakeExpo{}
	mgr := &PushManager{Store: s, Sender: expo, PerHour: 20}
	sent, err := mgr.NotifyOutgoing(context.Background(), "tg:1", "hi", "fallback")
	if err != nil || sent != 0 {
		t.Fatalf("sent=%d err=%v, want 0, nil", sent, err)
	}
	if len(expo.calls) != 0 {
		t.Fatalf("Expo called with no registered device: %+v", expo.calls)
	}
}

// TestNotifyOutgoingLongTextFallsBackToGenericBody checks the lock-screen
// privacy rule: a message that would need truncating is replaced wholesale
// by the generic fallback, never shown partially.
func TestNotifyOutgoingLongTextFallsBackToGenericBody(t *testing.T) {
	s, _ := newTestPushStore(t)
	_ = s.Register("tg:1", "tok", PushPlatformIOS)
	expo := &fakeExpo{}
	mgr := &PushManager{Store: s, Sender: expo, PerHour: 20}

	long := ""
	for i := 0; i < 30; i++ {
		long += "привет мир "
	}
	if _, err := mgr.NotifyOutgoing(context.Background(), "tg:1", long, "Новое сообщение от Ziz"); err != nil {
		t.Fatal(err)
	}
	if got := expo.calls[0][0].Body; got != "Новое сообщение от Ziz" {
		t.Fatalf("body = %q, want the fallback", got)
	}
}

// TestNotifyOutgoingMediaUsesGenericBody mirrors how router_push.go calls
// NotifyOutgoing with an empty text for photos/documents/voice notes.
func TestNotifyOutgoingMediaUsesGenericBody(t *testing.T) {
	s, _ := newTestPushStore(t)
	_ = s.Register("tg:1", "tok", PushPlatformIOS)
	expo := &fakeExpo{}
	mgr := &PushManager{Store: s, Sender: expo, PerHour: 20}
	if _, err := mgr.NotifyOutgoing(context.Background(), "tg:1", "", "Новое сообщение от Ziz"); err != nil {
		t.Fatal(err)
	}
	if got := expo.calls[0][0].Body; got != "Новое сообщение от Ziz" {
		t.Fatalf("body = %q, want the fallback", got)
	}
}

func TestNotifyOutgoingDeduplicatesIdenticalMessage(t *testing.T) {
	s, _ := newTestPushStore(t)
	_ = s.Register("tg:1", "tok", PushPlatformIOS)
	expo := &fakeExpo{}
	mgr := &PushManager{Store: s, Sender: expo, PerHour: 20}

	if _, err := mgr.NotifyOutgoing(context.Background(), "tg:1", "привет", "fallback"); err != nil {
		t.Fatal(err)
	}
	sent, err := mgr.NotifyOutgoing(context.Background(), "tg:1", "привет", "fallback")
	if err != nil {
		t.Fatal(err)
	}
	if sent != 0 {
		t.Fatalf("second identical send: sent = %d, want 0 (deduped)", sent)
	}
	if len(expo.calls) != 1 {
		t.Fatalf("Expo called %d times, want 1", len(expo.calls))
	}
	// A different message to the same person is not deduped.
	if _, err := mgr.NotifyOutgoing(context.Background(), "tg:1", "другое сообщение", "fallback"); err != nil {
		t.Fatal(err)
	}
	if len(expo.calls) != 2 {
		t.Fatalf("Expo called %d times, want 2 for a different message", len(expo.calls))
	}
}

func TestNotifyOutgoingDeviceNotRegisteredRemovesToken(t *testing.T) {
	s, _ := newTestPushStore(t)
	_ = s.Register("tg:1", "tokGood", PushPlatformIOS)
	_ = s.Register("tg:1", "tokStale", PushPlatformIOS)
	expo := &fakeExpo{errorForToken: map[string]string{"tokStale": "DeviceNotRegistered"}}
	mgr := &PushManager{Store: s, Sender: expo, PerHour: 20}

	sent, err := mgr.NotifyOutgoing(context.Background(), "tg:1", "hi", "fallback")
	if err != nil {
		t.Fatal(err)
	}
	if sent != 1 {
		t.Fatalf("sent = %d, want 1", sent)
	}
	remaining := s.TokensFor("tg:1")
	if len(remaining) != 1 || remaining[0].Token != "tokGood" {
		t.Fatalf("remaining = %+v, want only tokGood", remaining)
	}
}

func TestNotifyOutgoingRespectsHourlyLimit(t *testing.T) {
	s, now := newTestPushStore(t)
	_ = s.Register("tg:1", "tok", PushPlatformIOS)
	expo := &fakeExpo{}
	mgr := &PushManager{Store: s, Sender: expo, PerHour: 2}

	for i := 0; i < 2; i++ {
		text := "сообщение №" + string(rune('a'+i)) // distinct text so dedup doesn't interfere
		if _, err := mgr.NotifyOutgoing(context.Background(), "tg:1", text, "fallback"); err != nil {
			t.Fatal(err)
		}
	}
	sent, err := mgr.NotifyOutgoing(context.Background(), "tg:1", "сообщение-над-лимитом", "fallback")
	if err != nil {
		t.Fatal(err)
	}
	if sent != 0 {
		t.Fatalf("over the hourly limit: sent = %d, want 0", sent)
	}
	if len(expo.calls) != 2 {
		t.Fatalf("Expo called %d times, want 2 (the third must be blocked before it ever sends)", len(expo.calls))
	}

	*now = now.Add(time.Hour + time.Second)
	if _, err := mgr.NotifyOutgoing(context.Background(), "tg:1", "сообщение-после-окна", "fallback"); err != nil {
		t.Fatal(err)
	}
	if len(expo.calls) != 3 {
		t.Fatalf("after the window passed: Expo called %d times, want 3", len(expo.calls))
	}
}

func TestPushDeleteOwnerRemovesTokensAndLimit(t *testing.T) {
	s, _ := newTestPushStore(t)
	_ = s.Register("tg:1", "tokA", PushPlatformIOS)
	_ = s.Register("tg:1", "tokB", PushPlatformAndroid)
	_ = s.Register("tg:2", "tokC", PushPlatformIOS)
	if _, err := s.Allow("tg:1", 20); err != nil {
		t.Fatal(err)
	}

	n, err := s.DeleteOwner("tg:1")
	if err != nil || n == 0 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if len(s.TokensFor("tg:1")) != 0 {
		t.Fatalf("tg:1 still has tokens after DeleteOwner")
	}
	if len(s.TokensFor("tg:2")) != 1 {
		t.Fatalf("DeleteOwner touched someone else's token")
	}
	// The hourly budget reset too: a fresh Allow sequence starts clean.
	expo := &fakeExpo{}
	mgr := &PushManager{Store: s, Sender: expo, PerHour: 1}
	_ = s.Register("tg:1", "tokNew", PushPlatformIOS)
	if sent, err := mgr.NotifyOutgoing(context.Background(), "tg:1", "снова здесь", "fallback"); err != nil || sent != 1 {
		t.Fatalf("sent=%d err=%v, want 1, nil", sent, err)
	}
}

func TestPushStorePersistsAcrossReopen(t *testing.T) {
	dir := t.TempDir()
	key := testKey()
	s1, err := OpenPushStore(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	if err := s1.Register("tg:1", "tok", PushPlatformIOS); err != nil {
		t.Fatal(err)
	}
	s2, err := OpenPushStore(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	if targets := s2.TokensFor("tg:1"); len(targets) != 1 || targets[0].Token != "tok" {
		t.Fatalf("targets after reopen = %+v", targets)
	}
}

func TestNotifyOutgoingPropagatesSenderError(t *testing.T) {
	s, _ := newTestPushStore(t)
	_ = s.Register("tg:1", "tok", PushPlatformIOS)
	expo := &fakeExpo{err: errors.New("network down")}
	mgr := &PushManager{Store: s, Sender: expo, PerHour: 20}
	if _, err := mgr.NotifyOutgoing(context.Background(), "tg:1", "hi", "fallback"); err == nil {
		t.Fatal("expected the sender's error to propagate")
	}
}
