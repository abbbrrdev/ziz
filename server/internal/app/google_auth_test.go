package app

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/google"
)

func TestInvalidGoogleGrantSendsOneReconnectLink(t *testing.T) {
	scopes := strings.Join([]string{google.ScopeGmailReadonly, google.ScopeCalendarEvents, google.ScopeTasks}, " ")
	oauth := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := r.ParseForm(); err != nil {
			t.Fatal(err)
		}
		w.Header().Set("Content-Type", "application/json")
		if r.Form.Get("grant_type") == "refresh_token" {
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"error":"invalid_grant"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"access_token": "access", "refresh_token": "refresh", "expires_in": -3600, "scope": scopes,
		})
	}))
	defer oauth.Close()
	gsvc, err := google.Open(t.TempDir(), google.Config{ClientID: "client", ClientSecret: "secret", RedirectURL: "https://ziz.example.kz/oauth/google/callback"}, testMailSecretKey(),
		func(path string) string { return "https://ziz.example.kz" + path })
	if err != nil {
		t.Fatal(err)
	}
	gsvc.TokenEndpoint = oauth.URL
	handle := "+77011234567"
	start, err := gsvc.Connect(handle, []string{google.ScopeGmailReadonly, google.ScopeCalendarEvents, google.ScopeTasks})
	if err != nil {
		t.Fatal(err)
	}
	state := start[strings.LastIndex(start, "/")+1:]
	if _, _, err := testGoogleCallback(gsvc, context.Background(), "code", state); err != nil {
		t.Fatal(err)
	}

	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	a := &app{google: gsvc, log: log}
	im := &fakeIMessage{}
	r := router{im: im}
	a.setGoogleInvalidGrantHandler(r)
	if _, err := gsvc.Token(context.Background(), handle); !errors.Is(err, google.ErrInvalidGrant) {
		t.Fatalf("first token err=%v", err)
	}
	if _, err := gsvc.Token(context.Background(), handle); !errors.Is(err, google.ErrInvalidGrant) {
		t.Fatalf("second token err=%v", err)
	}
	if len(im.sent) != 1 || !strings.HasPrefix(im.sent[0], "Доступ к Google истёк — подключи заново: https://ziz.example.kz/oauth/google/start/") {
		t.Fatalf("notices=%q", im.sent)
	}
}
