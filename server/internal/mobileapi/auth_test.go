package mobileapi

import (
	"path/filepath"
	"testing"
	"time"
)

func testKey() []byte { return make([]byte, 32) }

func newTestAuthStore(t *testing.T) (*AuthStore, *time.Time) {
	t.Helper()
	s, err := OpenAuthStore(t.TempDir(), testKey())
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 11, 20, 10, 0, 0, 0, time.UTC)
	s.now = func() time.Time { return now }
	return s, &now
}

func TestAuthCodeLifecycle(t *testing.T) {
	s, _ := newTestAuthStore(t)
	code, err := s.IssueCode("tg:1")
	if err != nil {
		t.Fatal(err)
	}
	if len(code) != codeDigitsLen {
		t.Fatalf("code = %q, want %d digits", code, codeDigitsLen)
	}
	wrong := wrongCode(code)
	if err := s.VerifyCode("tg:1", wrong); err != ErrCodeWrong {
		t.Fatalf("wrong code %q (real %q): err = %v, want ErrCodeWrong", wrong, code, err)
	}
	if err := s.VerifyCode("tg:1", code); err != nil {
		t.Fatalf("correct code: err = %v", err)
	}
	// Consumed: the same code must not verify twice.
	if err := s.VerifyCode("tg:1", code); err != ErrNoPendingCode {
		t.Fatalf("replay: err = %v, want ErrNoPendingCode", err)
	}
}

// wrongCode returns a 6-digit string guaranteed to differ from code.
func wrongCode(code string) string {
	b := []byte(code)
	if b[0] == '9' {
		b[0] = '0'
	} else {
		b[0]++
	}
	return string(b)
}

func TestAuthCodeExpires(t *testing.T) {
	s, now := newTestAuthStore(t)
	code, err := s.IssueCode("tg:1")
	if err != nil {
		t.Fatal(err)
	}
	*now = now.Add(CodeTTL + time.Second)
	if err := s.VerifyCode("tg:1", code); err != ErrCodeExpired {
		t.Fatalf("err = %v, want ErrCodeExpired", err)
	}
}

func TestAuthCodeBlocksAfterTooManyAttempts(t *testing.T) {
	s, now := newTestAuthStore(t)
	if _, err := s.IssueCode("tg:1"); err != nil {
		t.Fatal(err)
	}
	var last error
	for i := 0; i < CodeAttempts; i++ {
		last = s.VerifyCode("tg:1", "wrong-"+string(rune('a'+i)))
	}
	if last != ErrCodeBlocked {
		t.Fatalf("after %d wrong attempts: err = %v, want ErrCodeBlocked", CodeAttempts, last)
	}
	// Still blocked even with the (unknowable) real code.
	if err := s.VerifyCode("tg:1", "123456"); err != ErrCodeBlocked {
		t.Fatalf("while blocked: err = %v, want ErrCodeBlocked", err)
	}
	*now = now.Add(CodeBlockFor + time.Second)
	// Block expired, but the original code is now gone too (new attempts
	// since issuance exceeded CodeAttempts) — a fresh IssueCode is required,
	// matching a real retry flow.
	if _, err := s.IssueCode("tg:1"); err != nil {
		t.Fatal(err)
	}
}

func TestAuthUnknownHandleHasNoPendingCode(t *testing.T) {
	s, _ := newTestAuthStore(t)
	if err := s.VerifyCode("tg:unknown", "123456"); err != ErrNoPendingCode {
		t.Fatalf("err = %v, want ErrNoPendingCode", err)
	}
}

func TestAuthRateLimit(t *testing.T) {
	s, now := newTestAuthStore(t)
	for i := 0; i < RateLimitMax; i++ {
		ok, err := s.Allow("h:tg:1")
		if err != nil || !ok {
			t.Fatalf("request %d: ok=%v err=%v", i, ok, err)
		}
	}
	if ok, err := s.Allow("h:tg:1"); err != nil || ok {
		t.Fatalf("over limit: ok=%v err=%v, want ok=false", ok, err)
	}
	*now = now.Add(RateLimitWin + time.Second)
	if ok, err := s.Allow("h:tg:1"); err != nil || !ok {
		t.Fatalf("after window: ok=%v err=%v, want ok=true", ok, err)
	}
}

func TestAuthTokenLifecycle(t *testing.T) {
	s, _ := newTestAuthStore(t)
	token, err := s.IssueToken("tg:1")
	if err != nil {
		t.Fatal(err)
	}
	if handle, ok := s.Resolve(token); !ok || handle != "tg:1" {
		t.Fatalf("resolve = %q, %v", handle, ok)
	}
	if _, ok := s.Resolve("not-a-real-token"); ok {
		t.Fatal("resolved a token that was never issued")
	}
	revoked, err := s.Revoke(token)
	if err != nil || !revoked {
		t.Fatalf("revoke: ok=%v err=%v", revoked, err)
	}
	if _, ok := s.Resolve(token); ok {
		t.Fatal("revoked token still resolves")
	}
}

func TestAuthDeleteOwnerRemovesEverything(t *testing.T) {
	s, _ := newTestAuthStore(t)
	token1, _ := s.IssueToken("tg:1")
	token2, _ := s.IssueToken("tg:1")
	if _, err := s.IssueCode("tg:1"); err != nil {
		t.Fatal(err)
	}
	n, err := s.DeleteOwner("tg:1")
	if err != nil || n == 0 {
		t.Fatalf("n=%d err=%v", n, err)
	}
	if _, ok := s.Resolve(token1); ok {
		t.Fatal("token1 still resolves")
	}
	if _, ok := s.Resolve(token2); ok {
		t.Fatal("token2 still resolves")
	}
	if err := s.VerifyCode("tg:1", "000000"); err != ErrNoPendingCode {
		t.Fatalf("pending code survived delete: err = %v", err)
	}
}

func TestAuthStorePersistsAcrossReopen(t *testing.T) {
	dir := t.TempDir()
	key := testKey()
	s1, err := OpenAuthStore(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	token, err := s1.IssueToken("tg:1")
	if err != nil {
		t.Fatal(err)
	}
	s2, err := OpenAuthStore(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	if handle, ok := s2.Resolve(token); !ok || handle != "tg:1" {
		t.Fatalf("resolve after reopen = %q, %v", handle, ok)
	}
}

func TestAuthSessionIdleAbsoluteExpiryAndRotation(t *testing.T) {
	s, now := newTestAuthStore(t)
	old, err := s.IssueToken("tg:1")
	if err != nil {
		t.Fatal(err)
	}
	rotated, err := s.RotateToken(old)
	if err != nil || rotated == old {
		t.Fatalf("rotate token=%t err=%v", rotated != "", err)
	}
	if _, ok := s.Resolve(old); ok {
		t.Fatal("old token survived rotation")
	}
	if h, ok := s.Resolve(rotated); !ok || h != "tg:1" {
		t.Fatalf("rotated token resolve=%q,%v", h, ok)
	}
	*now = now.Add(SessionIdleTTL)
	if _, ok := s.Resolve(rotated); ok {
		t.Fatal("idle session survived its deadline")
	}

	fresh, err := s.IssueToken("tg:1")
	if err != nil {
		t.Fatal(err)
	}
	*now = now.Add(SessionAbsoluteTTL)
	if _, ok := s.Resolve(fresh); ok {
		t.Fatal("session survived absolute deadline")
	}
}

func TestAuthSessionLegacyMigrationDoesNotResetIdleDeadline(t *testing.T) {
	s, now := newTestAuthStore(t)
	token, err := s.IssueToken("tg:1")
	if err != nil {
		t.Fatal(err)
	}
	key := hashString(token)
	s.mu.Lock()
	sess := s.d.Sessions[key]
	sess.LastActiveAt = time.Time{}
	s.d.Sessions[key] = sess
	if err := s.saveLocked(); err != nil {
		s.mu.Unlock()
		t.Fatal(err)
	}
	s.mu.Unlock()
	migrated, err := OpenAuthStore(filepath.Dir(filepath.Dir(s.path)), testKey())
	if err != nil {
		t.Fatal(err)
	}
	migrated.SetClock(func() time.Time { return *now })
	if h, ok := migrated.Resolve(token); !ok || h != "tg:1" {
		t.Fatalf("migrated token resolve=%q,%v", h, ok)
	}
	*now = now.Add(SessionIdleTTL)
	if _, ok := migrated.Resolve(token); ok {
		t.Fatal("legacy session was granted a fresh idle window")
	}
}
