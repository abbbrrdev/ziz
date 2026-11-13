package templates

import (
	"strings"
	"testing"
)

func TestLinks(t *testing.T) {
	if got := telURL("+7 (701) 234-56-78"); got != "tel:+77012345678" {
		t.Fatalf("telURL = %q", got)
	}
	if got := telURL("javascript:alert(1)"); strings.Contains(string(got), "javascript") {
		t.Fatalf("telURL kept a scheme: %q", got)
	}
	if got := waURL("8 701 234 56 78"); got != "https://wa.me/77012345678" {
		t.Fatalf("waURL = %q", got)
	}
	if got := socialLabel("instagram.com/madina"); got != "Instagram" {
		t.Fatalf("socialLabel = %q", got)
	}
	if got := initial("ăйгерим"); got != "Ă" {
		t.Fatalf("initial = %q", got)
	}
}

func TestBusinessCardJavascriptSocialIsNeutralised(t *testing.T) {
	out, err := RenderString(SiteContent{Kind: BusinessCard, Title: "X", Socials: []string{"javascript:alert(1)"}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, `href="javascript:`) {
		t.Fatal("javascript: link rendered")
	}
}

// Pages inline their fonts; keep every Kind well under a size that would hurt on mobile data.
func TestPageWeight(t *testing.T) {
	for _, k := range Kinds {
		out, err := RenderString(fixture(k))
		if err != nil {
			t.Fatal(err)
		}
		if n := len(out); n > 300<<10 {
			t.Fatalf("%s page is %d KB, want ≤ 300 KB", k, n>>10)
		}
	}
}
