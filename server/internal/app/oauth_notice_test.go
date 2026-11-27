package app

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/action"
	"github.com/rauan/ziz/internal/google"
)

func TestOAuthNoticeIsOwnerBoundAndCannotRevokeReplacement(t *testing.T) {
	a, svc, _ := newGoogleCallbackTestApp(t)
	actions, err := action.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	a.actions = actions
	a.log = slog.New(slog.NewTextHandler(io.Discard, nil))
	owner := "+7001"
	state := callbackState(t, svc, owner, []string{google.ScopeCalendarEvents})
	if _, _, err := testGoogleCallback(svc, context.Background(), "code", state); err != nil {
		t.Fatal(err)
	}
	generation, err := svc.Generation(owner)
	if err != nil {
		t.Fatal(err)
	}
	revoked := 0
	endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { revoked++; w.WriteHeader(http.StatusOK) }))
	defer endpoint.Close()
	svc.RevokeEndpoint = endpoint.URL
	im := &fakeIMessage{}
	r := router{im: im}
	if err := a.sendOAuthNotice(context.Background(), &dispatcher{out: r}, owner, "google", "Google Calendar", "owner@example.test", generation); err != nil {
		t.Fatal(err)
	}
	if len(im.sent) != 1 || !strings.Contains(im.sent[0], "owner@example.test") || !strings.Contains(im.sent[0], "Это не я") {
		t.Fatalf("notice: %q", im.sent)
	}
	if _, err := actions.ResolveNumber("+7002", "", "", "1"); err == nil {
		t.Fatal("other owner resolved action")
	}
	act, err := actions.ResolveNumber(owner, "", "", "1")
	if err != nil {
		t.Fatal(err)
	}
	state = callbackState(t, svc, owner, []string{google.ScopeCalendarEvents})
	if _, _, err = testGoogleCallback(svc, context.Background(), "code", state); err != nil {
		t.Fatal(err)
	}
	if !a.handleOAuthNoticeAction(context.Background(), r, owner, act) {
		t.Fatal("notice was not handled")
	}
	if revoked != 0 || !svc.Connected(owner) {
		t.Fatal("stale action revoked the new grant")
	}
	if !strings.Contains(im.sent[len(im.sent)-1], "старому") {
		t.Fatalf("stale reply: %q", im.sent)
	}
	current, err := svc.Generation(owner)
	if err != nil || current == generation {
		t.Fatalf("generation not changed: %v", err)
	}
	if err := a.sendOAuthNotice(context.Background(), &dispatcher{out: r}, owner, "google", "Google Calendar", "owner@example.test", current); err != nil {
		t.Fatal(err)
	}
	act, err = actions.ResolveNumber(owner, "", "", "1")
	if err != nil {
		t.Fatal(err)
	}
	if !a.handleOAuthNoticeAction(context.Background(), r, owner, act) || revoked != 1 || svc.Connected(owner) {
		t.Fatal("valid action did not revoke")
	}
	if _, err = actions.Resolve(act.ID, owner, "", ""); !errors.Is(err, action.ErrExpired) {
		t.Fatalf("button reused: %v", err)
	}
}

// identityTestTransport avoids network access in callback fixtures.
type identityTestTransport struct{}

func (identityTestTransport) RoundTrip(*http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(`{"email":"owner@example.test","email_verified":true}`))}, nil
}

type failingNoticeSender struct{}

func (failingNoticeSender) Send(context.Context, string, string) error {
	return errors.New("delivery unavailable")
}
func (failingNoticeSender) Typing(context.Context, string)                        {}
func (failingNoticeSender) OfferLocation(context.Context, string, string, string) {}

func TestFailedOAuthNoticeDisablesGrant(t *testing.T) {
	a, svc, _ := newGoogleCallbackTestApp(t)
	state := callbackState(t, svc, "+7001", []string{google.ScopeCalendarEvents})
	if _, _, err := testGoogleCallback(svc, context.Background(), "code", state); err != nil {
		t.Fatal(err)
	}
	revoked := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { revoked++; w.WriteHeader(http.StatusServiceUnavailable) }))
	defer server.Close()
	svc.RevokeEndpoint = server.URL
	if err := a.notifyOAuthConnected(context.Background(), &dispatcher{out: failingNoticeSender{}}, "+7001", "google", "Google Calendar"); err == nil {
		t.Fatal("delivery failure ignored")
	}
	if revoked != 1 || svc.Connected("+7001") {
		t.Fatal("grant remained usable after failed notice")
	}
}
