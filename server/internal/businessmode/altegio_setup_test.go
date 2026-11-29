package businessmode

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAltegioSetupOwnerConfirmationAndEncryption(t *testing.T) {
	hits := 0
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		switch r.URL.Path {
		case "/locations/12/appointments":
			if r.Header.Get("Authorization") != "Bearer partner, User companysecret" {
				t.Error("company authorization")
			}
			w.Write([]byte(`{"success":true,"data":[]}`))
		case "/book_services/12":
			if r.Header.Get("Authorization") != "Bearer partner" {
				t.Error("partner authorization")
			}
			w.Write([]byte(`{"success":true,"data":{"services":[{"id":1,"title":"Стрижка"}]}}`))
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			w.WriteHeader(404)
		}
	}))
	defer httpServer.Close()
	dir := t.TempDir()
	key := bytes.Repeat([]byte{1}, 32)
	store, err := Open(dir, key)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.Put(1, Profile{OwnerID: 1, ConnectionID: "c", Name: "Salon", Permission: Book}); err != nil {
		t.Fatal(err)
	}
	s, err := NewAltegioSetup(store, "partner", httpServer.URL, httpServer.Client(), time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Begin(1, "c"); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = s.Input(context.Background(), 1, "c", "12"); err != nil {
		t.Fatal(err)
	}
	preview, nonce, ready, err := s.Input(context.Background(), 1, "c", "companysecret")
	if err != nil || !ready || nonce == "" || strings.Contains(preview, "companysecret") || hits != 2 {
		t.Fatalf("validation: %v %v", ready, err)
	}
	p, _ := store.Get(1, "c")
	if p.AltegioToken != "" {
		t.Fatal("saved before confirmation")
	}
	if err = s.Confirm(2, "c", nonce); err == nil {
		t.Fatal("other owner confirmed")
	}
	if err = s.Confirm(1, "c", nonce); err != nil {
		t.Fatal(err)
	}
	if err = s.Confirm(1, "c", nonce); err == nil {
		t.Fatal("replay confirmed")
	}
	p, _ = store.Get(1, "c")
	if p.Provider != "altegio" || p.AltegioCompanyID != "12" || p.AltegioToken != "companysecret" {
		t.Fatal("profile incomplete")
	}
	raw, err := os.ReadFile(filepath.Join(dir, "business_mode.json"))
	if err != nil || bytes.Contains(raw, []byte("companysecret")) {
		t.Fatal("plaintext token")
	}
}
func TestAltegioRejectsBadCompanyToken(t *testing.T) {
	h := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(401) }))
	defer h.Close()
	store, _ := Open(t.TempDir(), bytes.Repeat([]byte{1}, 32))
	store.Put(1, Profile{OwnerID: 1, ConnectionID: "c", Name: "Salon", Permission: Book})
	s, _ := NewAltegioSetup(store, "partner", h.URL, h.Client(), time.UTC)
	s.Begin(1, "c")
	s.Input(context.Background(), 1, "c", "12")
	_, _, _, err := s.Input(context.Background(), 1, "c", "badsecret")
	if err == nil || strings.Contains(err.Error(), "badsecret") {
		t.Fatal("bad token accepted or exposed")
	}
	p, _ := store.Get(1, "c")
	if p.Provider == "altegio" {
		t.Fatal("stored unverified token")
	}
}

func TestAltegioSetupInterceptAfterRestart(t *testing.T) {
	dir := t.TempDir()
	key := bytes.Repeat([]byte{3}, 32)
	profiles, _ := Open(dir, key)
	profiles.Put(1, Profile{OwnerID: 1, ConnectionID: "c", Name: "Salon", Permission: Book})
	s, err := OpenAltegioSetup(dir, key, profiles, "partner", "", nil, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Begin(1, "c"); err != nil {
		t.Fatal(err)
	}
	if _, _, _, err = s.Input(context.Background(), 1, "c", "12"); err != nil {
		t.Fatal(err)
	}
	s, err = OpenAltegioSetup(dir, key, profiles, "", "", nil, time.UTC)
	if err != nil {
		t.Fatal(err)
	}
	if !s.Active(1, "c") {
		t.Fatal("secret input may reach the model after restart")
	}
	_, _, _, err = s.Input(context.Background(), 1, "c", "secret")
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatal("missing partner accepted or secret exposed")
	}
}
