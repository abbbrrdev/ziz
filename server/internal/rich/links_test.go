package rich

import (
	"strings"
	"testing"
)

func cakes(urls ...string) Options {
	o := Options{Title: "Торты Тәп-Тәтті"}
	for i, u := range urls {
		o.Items = append(o.Items, Option{Title: []string{"Трилече", "Медовик", "Наполеон"}[i], Price: "12 000 ₸", URL: u})
	}
	return o
}

func TestLinkKindInference(t *testing.T) {
	cases := []struct {
		o    Options
		want string
	}{
		{cakes("https://taptatti.kz/ru", "https://taptatti.kz/ru"), KindProduct},
		{Options{Items: []Option{{Title: "Дюна", URL: "https://kino.kz/x", Price: "2 500 ₸"}, {Title: "b"}}}, KindTickets},
		{Options{Items: []Option{{Title: "Кафе", MapURL: "https://2gis.kz/g"}, {Title: "b"}}}, KindPlace},
		{Options{Items: []Option{{Title: "a", URL: "https://x.kz"}, {Title: "b"}}}, KindLink},
		{Options{Kind: "PRODUCT", Items: []Option{{Title: "a", URL: "https://kino.kz/x"}}}, KindProduct},
	}
	for i, c := range cases {
		if got := c.o.LinkKind(); got != c.want {
			t.Errorf("case %d: LinkKind() = %q, want %q", i, got, c.want)
		}
	}
}

func TestPlainListProductsSharedURLOnce(t *testing.T) {
	u := "https://taptatti.kz/ru"
	got := cakes(u, u, u).PlainList()
	if strings.Contains(got, "🎟") {
		t.Fatalf("product list rendered as tickets: %q", got)
	}
	if n := strings.Count(got, u); n != 1 {
		t.Fatalf("shared URL printed %d times, want 1: %q", n, got)
	}
	if !strings.Contains(got, "📋 "+u) {
		t.Fatalf("missing menu line: %q", got)
	}
}

func TestPlainListProductsPerItemURL(t *testing.T) {
	got := cakes("https://taptatti.kz/ru/p/1", "https://taptatti.kz/ru/p/2").PlainList()
	if !strings.Contains(got, "🛍 https://taptatti.kz/ru/p/1") || !strings.Contains(got, "🛍 https://taptatti.kz/ru/p/2") {
		t.Fatalf("per-product links missing: %q", got)
	}
}
