package app

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/rauan/ziz/internal/connector"
)

type revokeTransport func(*http.Request) (*http.Response, error)

func (f revokeTransport) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestMyDataConnectorDeletionRevokesAndRetainsFailures(t *testing.T) {
	a := newMyDataTestApp(t)
	cs, err := connector.Open(t.TempDir(), bytes.Repeat([]byte{9}, 32))
	if err != nil {
		t.Fatal(err)
	}
	a.connectors = cs
	a.connectorOAuth = connector.NewOAuth(cs, func(p string) string { return p })
	for _, x := range []connector.Connector{
		{Owner: "tg:one", Name: "good", URL: "https://1.1.1.1/mcp", Auth: "oauth", Token: "good-token", OAuthClientID: "client", OAuthRevocationEndpoint: "https://1.1.1.1/revoke"},
		{Owner: "tg:one", Name: "bad", URL: "https://1.1.1.1/mcp", Auth: "oauth", Token: "bad-token", OAuthClientID: "client", OAuthRevocationEndpoint: "https://1.1.1.1/revoke"},
		{Owner: "tg:two", Name: "other", URL: "https://1.1.1.1/mcp", Auth: "oauth", Token: "other-token", OAuthClientID: "client", OAuthRevocationEndpoint: "https://1.1.1.1/revoke"},
	} {
		if _, err := cs.Add(context.Background(), x); err != nil {
			t.Fatal(err)
		}
	}
	fail := true
	seen := map[string]int{}
	a.connectorOAuth.HTTP = &http.Client{Transport: revokeTransport(func(r *http.Request) (*http.Response, error) {
		if err := r.ParseForm(); err != nil {
			t.Error(err)
		}
		token := r.Form.Get("token")
		seen[token]++
		status := http.StatusOK
		if token == "bad-token" && fail {
			status = http.StatusServiceUnavailable
		}
		return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(""))}, nil
	})}
	m := newMyDataTestManager(a)
	if _, err := m.erase(context.Background(), "tg:one"); err == nil {
		t.Fatal("deletion reported success despite provider failure")
	}
	if seen["good-token"] != 1 || seen["bad-token"] != 1 || seen["other-token"] != 0 {
		t.Fatalf("incorrect provider requests: %v", seen)
	}
	if _, err := cs.Get("tg:one", "good"); err == nil {
		t.Fatal("successfully revoked connector retained")
	}
	if _, err := cs.Get("tg:one", "bad"); !errors.Is(err, connector.ErrRevocationPending) {
		t.Fatalf("failed connector still accessible: %v", err)
	}
	if _, err := cs.Get("tg:two", "other"); err != nil {
		t.Fatal("other owner was changed")
	}
	fail = false
	if n, err := a.disconnectOwnerConnectors(context.Background(), "tg:one"); err != nil || n != 1 {
		t.Fatalf("retry n=%d err=%v", n, err)
	}
}
