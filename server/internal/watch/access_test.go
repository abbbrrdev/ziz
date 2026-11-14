package watch

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCheckAccessRefusesResearchedBlockedSites(t *testing.T) {
	for _, u := range []string{
		"https://krisha.kz/a/show/123",
		"https://www.kolesa.kz/a/show/456",
		"https://kaspi.kz/shop/p/x",
		"https://olx.kz/d/obyavlenie/x",
		"https://ticketon.kz/show/x",
	} {
		ok, reason, err := CheckAccess(context.Background(), http.DefaultClient, u)
		if err != nil {
			t.Fatalf("%s: unexpected error %v", u, err)
		}
		if ok {
			t.Fatalf("%s: must be refused (researched as not allowing automated access)", u)
		}
		if reason == "" {
			t.Fatalf("%s: refusal must come with a reason to tell the person", u)
		}
	}
}

func TestCheckAccessAllowsSiteWithNoRobotsRestriction(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r) // no robots.txt at all
	}))
	defer srv.Close()

	ok, reason, err := CheckAccess(context.Background(), srv.Client(), srv.URL+"/feed.xml")
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatalf("a site with no robots.txt must be allowed, got reason %q", reason)
	}
}

func TestCheckAccessRespectsDisallow(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			w.Write([]byte("User-agent: *\nDisallow: /private/\n"))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	ok, _, err := CheckAccess(context.Background(), srv.Client(), srv.URL+"/private/feed.xml")
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatal("a path under Disallow must be refused")
	}

	ok, _, err = CheckAccess(context.Background(), srv.Client(), srv.URL+"/public/feed.xml")
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("a path outside Disallow must be allowed")
	}
}

func TestCheckAccessAllowOverridesDisallowOnLongerMatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/robots.txt" {
			w.Write([]byte("User-agent: *\nDisallow: /feeds/\nAllow: /feeds/public/\n"))
			return
		}
		http.NotFound(w, r)
	}))
	defer srv.Close()

	ok, _, err := CheckAccess(context.Background(), srv.Client(), srv.URL+"/feeds/public/a.xml")
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("the more specific Allow rule must win over the shorter Disallow")
	}
}

func TestParseRobotsIgnoresGroupsForOtherAgents(t *testing.T) {
	rules := parseRobots(strings.NewReader("User-agent: Googlebot\nDisallow: /\nUser-agent: *\nAllow: /\n"))
	if !rules.allowed("/anything") {
		t.Fatal("a Disallow scoped to a different agent must not apply to us")
	}
}
