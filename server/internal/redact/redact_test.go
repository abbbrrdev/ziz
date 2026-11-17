package redact

import (
	"context"
	"errors"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestSecretMasksURLEmbeddedToken(t *testing.T) {
	err := errors.New(`Post "https://api.telegram.org/bot123456:ABC-DEF/getUpdates": context deadline exceeded`)
	got := Secret(err, "123456:ABC-DEF")
	if strings.Contains(got.Error(), "123456:ABC-DEF") {
		t.Fatalf("token survived redaction: %q", got.Error())
	}
	if !strings.Contains(got.Error(), "bot***") {
		t.Fatalf("expected bot*** marker, got %q", got.Error())
	}
}

func TestSecretMasksQueryKey(t *testing.T) {
	err := errors.New(`Get "https://catalog.api.2gis.com/3.0/items?key=sEcReT123&q=cafe": dial tcp: i/o timeout`)
	got := Secret(err, "sEcReT123")
	if strings.Contains(got.Error(), "sEcReT123") {
		t.Fatalf("key survived redaction: %q", got.Error())
	}
	if !strings.Contains(got.Error(), "key=***") {
		t.Fatalf("expected key=*** marker, got %q", got.Error())
	}
}

func TestSecretNoopWhenAbsent(t *testing.T) {
	err := errors.New("telegram: 429 too many requests")
	got := Secret(err, "some-token")
	if got != err {
		t.Error("expected the exact same error value when the secret never appears")
	}
}

func TestSecretNilError(t *testing.T) {
	if Secret(nil, "x") != nil {
		t.Error("expected nil in, nil out")
	}
}

func TestSecretIgnoresEmptySecrets(t *testing.T) {
	err := errors.New("boom")
	if got := Secret(err, "", ""); got != err {
		t.Error("expected the exact same error value for only-empty secrets")
	}
}

// TestSecretAgainstRealTimeout exercises the actual *url.Error path a real
// HTTP client produces on a timeout, not just a hand-written string, so the
// test tracks net/http's real error formatting rather than an assumption
// about it.
func TestSecretAgainstRealTimeout(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	// A listener that never accepts simulates a server that hangs — the
	// client's own short timeout, not a connection refusal, triggers the error.
	client := &http.Client{Timeout: 50 * time.Millisecond}
	const token = "123456:AAHiddenBotToken"
	url := "http://" + ln.Addr().String() + "/bot" + token + "/getUpdates"
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	_, doErr := client.Do(req)
	if doErr == nil {
		t.Fatal("expected a timeout error")
	}
	if !strings.Contains(doErr.Error(), token) {
		t.Fatalf("test assumption broken: real *url.Error no longer embeds the URL: %v", doErr)
	}
	redacted := Secret(doErr, token)
	if strings.Contains(redacted.Error(), token) {
		t.Fatalf("token survived redaction of a real timeout error: %q", redacted.Error())
	}
}
