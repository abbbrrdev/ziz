package app

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOAuthAccountReadsVerifiedIdentityAndNeverFollowsRedirect(t *testing.T) {
	token := "secret-token"
	targetHit := false
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { targetHit = true }))
	defer target.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Error("missing bearer")
		}
		switch r.URL.Path {
		case "/google":
			w.Write([]byte(`{"email":"owner@example.test","email_verified":true}`))
		case "/unverified":
			w.Write([]byte(`{"email":"owner@example.test","email_verified":false}`))
		case "/github":
			w.Write([]byte(`{"login":"example-user"}`))
		case "/redirect":
			http.Redirect(w, r, target.URL, http.StatusFound)
		}
	}))
	defer srv.Close()
	for _, tc := range []struct{ path, want string }{{"/google", "owner@example.test"}, {"/github", "example-user"}, {"/unverified", ""}, {"/redirect", ""}} {
		got, err := oauthAccount(context.Background(), srv.URL+tc.path, token, srv.Client())
		if got != tc.want || (tc.want == "" && err == nil) {
			t.Fatalf("%s got %q, %v", tc.path, got, err)
		}
		if err != nil && strings.Contains(err.Error(), token) {
			t.Fatal("token leaked in error")
		}
	}
	if targetHit {
		t.Fatal("identity request followed redirect")
	}
}
