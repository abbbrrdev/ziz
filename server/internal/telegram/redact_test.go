package telegram

import (
	"context"
	"io"
	"log/slog"
	"net"
	"strings"
	"testing"
	"time"
)

// TestTokenNeverLeaksOnNetworkFailure reproduces the reported bug: a
// transport-level failure (here, a connection timeout, same family as the
// "telegram: getUpdates failed" log line) used to surface the bot token
// baked into the request URL via Go's *url.Error. Covers both a plain
// call() (used by getUpdates/sendMessage/...) and a multipart send (voice),
// since each builds its own request.
func TestTokenNeverLeaksOnNetworkFailure(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	const token = "123456:AAHiddenBotTokenForTest"
	c := New(token, slog.New(slog.NewTextHandler(io.Discard, nil)))
	c.BaseURL = "http://" + ln.Addr().String()
	c.HTTP.Timeout = 50 * time.Millisecond

	assertNoToken := func(t *testing.T, err error) {
		t.Helper()
		if err == nil {
			t.Fatal("expected a timeout error")
		}
		if strings.Contains(err.Error(), token) {
			t.Fatalf("bot token leaked into error: %q", err.Error())
		}
	}

	t.Run("call", func(t *testing.T) {
		err := c.call(context.Background(), "getUpdates", map[string]any{"timeout": 30}, nil)
		assertNoToken(t, err)
	})
	t.Run("SendVoice", func(t *testing.T) {
		err := c.SendVoice(context.Background(), 1, []byte("OggS"))
		assertNoToken(t, err)
	})
	t.Run("DownloadFile getFile leg", func(t *testing.T) {
		_, err := c.DownloadFile(context.Background(), "file1")
		assertNoToken(t, err)
	})
}
