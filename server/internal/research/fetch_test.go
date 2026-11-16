package research

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestExtractTextStripsScriptStyleAndTags(t *testing.T) {
	html := `<html><head><style>body{color:red}</style></head><body>
		<script>alert(1)</script>
		<h1>Заголовок</h1><p>Привет &amp; мир.</p>
	</body></html>`
	got := extractText(html)
	if strings.Contains(got, "alert") || strings.Contains(got, "color:red") {
		t.Fatalf("script/style leaked into text: %q", got)
	}
	if !strings.Contains(got, "Заголовок") || !strings.Contains(got, "Привет & мир.") {
		t.Fatalf("extracted text missing content: %q", got)
	}
}

func TestExtractTextTruncatesToMaxPageChars(t *testing.T) {
	long := strings.Repeat("слово ", 2000)
	got := extractText("<p>" + long + "</p>")
	if len([]rune(got)) > maxPageChars {
		t.Fatalf("text not truncated: %d runes", len([]rune(got)))
	}
}

func TestFetchPageRespectsRobotsTxt(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			w.Write([]byte("User-agent: *\nDisallow: /private\n"))
		case "/private/page":
			w.Write([]byte("<html><body>секрет</body></html>"))
		}
	}))
	defer srv.Close()

	c := &pageClient{HTTP: srv.Client()}
	_, ok, reason, err := c.fetchPage(context.Background(), srv.URL+"/private/page")
	if err != nil {
		t.Fatal(err)
	}
	if ok {
		t.Fatal("expected robots.txt to block this page")
	}
	if reason == "" {
		t.Fatal("expected a reason")
	}
}

func TestFetchPageReturnsExtractedTextWhenAllowed(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/robots.txt":
			http.NotFound(w, r)
		case "/article":
			w.Header().Set("Content-Type", "text/html")
			w.Write([]byte("<html><body><h1>Кофейни Астаны</h1><p>Рынок растёт.</p></body></html>"))
		}
	}))
	defer srv.Close()

	c := &pageClient{HTTP: srv.Client()}
	text, ok, _, err := c.fetchPage(context.Background(), srv.URL+"/article")
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		t.Fatal("expected the page to be readable")
	}
	if !strings.Contains(text, "Кофейни Астаны") || !strings.Contains(text, "Рынок растёт") {
		t.Fatalf("text = %q", text)
	}
}

func TestFetchPageHonorsBlockedHostsList(t *testing.T) {
	c := &pageClient{HTTP: http.DefaultClient}
	_, ok, reason, err := c.fetchPage(context.Background(), "https://krisha.kz/some/page")
	if err != nil {
		t.Fatal(err)
	}
	if ok || reason == "" {
		t.Fatalf("expected krisha.kz to be refused with a reason, got ok=%v reason=%q", ok, reason)
	}
}
