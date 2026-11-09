package httpapi

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type testAgent struct{}

func (testAgent) Handle(context.Context, string, string) ([]string, error) {
	return []string{"ok"}, nil
}

type testSender struct{}

func (testSender) Send(context.Context, string, string) error { return nil }

func TestPanelRequiresBearerJSON(t *testing.T) {
	h := New(testAgent{}, testSender{}, time.Now(), "panel-token")
	request := func(auth, contentType string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(http.MethodPost, "/v1/chat", strings.NewReader(`{"from":"tg:1","text":"привет"}`))
		r.Header.Set("Authorization", auth)
		r.Header.Set("Content-Type", contentType)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if got := request("", "application/json"); got.Code != http.StatusUnauthorized {
		t.Fatalf("no token status=%d", got.Code)
	}
	if got := request("Bearer panel-token", "text/plain"); got.Code != http.StatusUnsupportedMediaType {
		t.Fatalf("non-json status=%d", got.Code)
	}
	if got := request("Bearer panel-token", "application/json; charset=utf-8"); got.Code != http.StatusOK {
		t.Fatalf("authorized json status=%d body=%s", got.Code, got.Body.String())
	}
	health := httptest.NewRecorder()
	h.ServeHTTP(health, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if health.Code != http.StatusOK {
		t.Fatalf("health status=%d", health.Code)
	}
}

func TestPanelActionsDisabledWithoutToken(t *testing.T) {
	h := New(testAgent{}, testSender{}, time.Now(), "")
	r := httptest.NewRequest(http.MethodPost, "/v1/send", strings.NewReader(`{"to":"tg:1","text":"x"}`))
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusNotFound {
		t.Fatalf("panel action without token status=%d", w.Code)
	}
}
